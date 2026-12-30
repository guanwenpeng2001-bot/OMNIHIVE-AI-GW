package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type tpmBoundaryRepository struct {
	unlimitedTPMRepository
	rejection    error
	commands     []TPMReservationCommand
	releases     []int
	releaseError error
}

func (r *tpmBoundaryRepository) ReleaseUnsentTPMAttempt(_ context.Context, identity TPMReservationIdentity) error {
	r.releases = append(r.releases, identity.AttemptIndex)
	return r.releaseError
}

func (r *tpmBoundaryRepository) ReserveTPMAttempt(_ context.Context, command TPMReservationCommand) (*TPMReservation, error) {
	r.commands = append(r.commands, command)
	if r.rejection != nil {
		return nil, r.rejection
	}
	return &TPMReservation{TPMReservationIdentity: command.TPMReservationIdentity, Estimate: 25, Fingerprint: command.Fingerprint}, nil
}
func boundaryTPMPlan(repository *tpmBoundaryRepository, execution string) *GatewayRequestPlan {
	plan := NewGatewayRequestPlan(GatewayRequestSpec{WorkspaceID: 1, APIKeyID: 2, BillingGroupID: 3, ExecutionID: execution})
	plan.settlement = NewUsageSettlementService(repository, nil, nil)
	return plan
}

func TestGatewayTPM_AllTokenEntrypointsReserveBeforeUpstream(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses", "/v1beta/models/model:generateContent", "/v1/embeddings", "/v1/rerank", "/v1/audio/transcriptions", "/v1/images/generations", "/v1/batches"} {
		t.Run(path, func(t *testing.T) {
			repository := &tpmBoundaryRepository{rejection: &TPMLimitExceeded{Scope: TPMScopeGroup, ResetAt: time.Now().Add(time.Minute)}}
			plan := boundaryTPMPlan(repository, "request")
			request, _ := http.NewRequestWithContext(WithGatewayRequestPlan(context.Background(), plan), http.MethodPost, "https://fixture.invalid"+path, strings.NewReader(`{"model":"model","max_tokens":10}`))
			sends := 0
			send := func(*http.Request) (*http.Response, error) {
				sends++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			}
			_, err := generationHTTP(request, 4, send)
			require.True(t, IsTPMAdmissionError(err))
			require.Zero(t, sends)
			require.Len(t, repository.commands, 1)
			require.Equal(t, int64(3), repository.commands[0].BillingGroupID)
			repository.rejection = nil
			response, err := generationHTTP(request, 4, send)
			require.NoError(t, err)
			require.Equal(t, 1, sends)
			_ = response.Body.Close()
		})
	}
}

func TestGatewayTPM_TransportFailureRespectsSendEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		unsent bool
	}{
		{"proxy connect", &ProxyConnectFailure{Cause: io.EOF}, true},
		{"proxy TLS handshake", &ProxyTLSHandshakeFailure{Cause: io.EOF}, true},
		{"direct TLS handshake", &UpstreamSendError{Cause: io.EOF, Unsent: true}, true},
		{"unattributed EOF", io.EOF, false},
		{"error text without handshake evidence", errors.New("TLS handshake failed"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &tpmBoundaryRepository{}
			plan := boundaryTPMPlan(repo, "transport")
			ctx, cancel := WithAttemptBudget(WithGatewayRequestPlan(t.Context(), plan), 2, time.Minute)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://fixture.invalid/v1/responses", strings.NewReader("{}"))
			require.NoError(t, err)
			_, err = generationHTTP(req, 4, func(*http.Request) (*http.Response, error) {
				return nil, tc.err
			})
			require.ErrorIs(t, err, tc.err)
			if tc.unsent {
				require.Equal(t, []int{1}, repo.releases)
				require.Nil(t, plan.TPMReceiptIdentity(4))
				require.NoError(t, CheckAttemptBudget(ctx))
			} else {
				require.Empty(t, repo.releases)
				require.NotNil(t, plan.TPMReceiptIdentity(4))
				require.ErrorIs(t, CheckAttemptBudget(ctx), ErrAttemptOutcomeUnknown)
			}
		})
	}
}

func TestGatewayTPM_RetriesFailedPrewriteReleaseAtFinalization(t *testing.T) {
	repo := &tpmBoundaryRepository{releaseError: io.ErrClosedPipe}
	plan := boundaryTPMPlan(repo, "retry-release")
	finish, err := BeginGenerationAttempt(WithGatewayRequestPlan(t.Context(), plan), 4)
	require.NoError(t, err)
	finish(0, &ProxyTLSHandshakeFailure{Cause: io.EOF})
	require.Equal(t, []int{1}, repo.releases)
	repo.releaseError = nil
	plan.Finalize(false)
	require.Equal(t, []int{1, 1}, repo.releases)
}

func TestGatewayTPM_WebSocketTurnsHaveDistinctReservations(t *testing.T) {
	repository := &tpmBoundaryRepository{}
	for _, execution := range []string{"socket:turn:1", "socket:turn:2"} {
		plan := boundaryTPMPlan(repository, execution)
		sends := 0
		err := generationWS(WithGatewayRequestPlan(context.Background(), plan), 4, map[string]any{"type": "response.create", "model": "model", "max_output_tokens": 10}, func(context.Context) error { sends++; return nil })
		require.NoError(t, err)
		require.Equal(t, 1, sends)
	}
	require.Len(t, repository.commands, 2)
	require.NotEqual(t, repository.commands[0].ExecutionID, repository.commands[1].ExecutionID)
}

func TestTPMEstimate_FinalWireBoundsAndCandidates(t *testing.T) {
	input := int64(100)
	no := false
	record := CapabilityRecord{Source: "approved-fixture", LiteLLMCapabilityFields: LiteLLMCapabilityFields{MaxInputTokens: &input, SupportsReasoning: &no}}
	estimate := estimateTPMFromRecord([]byte(`{"max_completion_tokens":12,"n":3,"tools":[{"type":"function"}]}`), "/chat/completions", record)
	total, err := estimate.Tokens()
	require.NoError(t, err)
	require.Equal(t, int64(136), total)
	for _, body := range []string{`{}`, `{"max_tokens":"12"}`, `{"max_tokens":1.2}`, `{"max_tokens":12,"previous_response_id":"remote"}`, `{"max_tokens":12,"input_image":"url"}`} {
		_, err := estimateTPMFromRecord([]byte(body), "/responses", record).Tokens()
		require.ErrorIs(t, err, ErrTPMEstimateUnavailable)
	}
	estimate = estimateTPMFromRecord([]byte(`{"input":["first","second"]}`), "/embeddings", record)
	total, err = estimate.Tokens()
	require.NoError(t, err)
	require.Equal(t, int64(200), total)
}

func TestTPMUsage_FailedAttemptNormalization(t *testing.T) {
	usage, known := normalizedTPMFailureUsage([]byte(`{"usage":{"prompt_tokens":30,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":20}}}`))
	require.True(t, known)
	total, err := TPMUsageTokens(usage)
	require.NoError(t, err)
	require.Equal(t, int64(37), total)
	for _, body := range []string{`{"usage":{"input_tokens":12}}`, `{"usage":{"input_tokens":1.2,"output_tokens":0}}`, `{"usage":{"input_tokens":9223372036854775808,"output_tokens":0}}`} {
		_, known := normalizedTPMFailureUsage([]byte(body))
		require.False(t, known)
	}
}

func TestTPMUsage_FailedAttemptCacheAliasesAndGemini(t *testing.T) {
	usage, known := normalizedTPMFailureUsage([]byte(`{"usage":{"prompt_tokens":1510,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":1200,"cache_write_tokens":100,"cache_creation_input_tokens":300}}}`))
	require.True(t, known)
	require.Equal(t, 10, usage.InputTokens)
	require.Equal(t, 1200, usage.CacheReadTokens)
	require.Equal(t, 300, usage.CacheCreationTokens)
	total, err := TPMUsageTokens(usage)
	require.NoError(t, err)
	require.Equal(t, int64(1530), total)

	usage, known = normalizedTPMFailureUsage([]byte(`{"usage":{"prompt_tokens":100,"completion_tokens":5,"prompt_cache_hit_tokens":80}}`))
	require.True(t, known)
	require.Equal(t, 20, usage.InputTokens)
	require.Equal(t, 80, usage.CacheReadTokens)

	usage, known = normalizedTPMFailureUsage([]byte(`{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":20,"cachedContentTokenCount":30,"thoughtsTokenCount":50}}`))
	require.True(t, known)
	require.Equal(t, 70, usage.InputTokens)
	require.Equal(t, 70, usage.OutputTokens)
	require.Equal(t, 30, usage.CacheReadTokens)
}

func TestGatewayTPM_MissingAuthoritativeStorageFailsClosed(t *testing.T) {
	plan := NewGatewayRequestPlan(GatewayRequestSpec{WorkspaceID: 1, APIKeyID: 2, ExecutionID: "unavailable"})
	_, err := BeginGenerationAttempt(WithGatewayRequestPlan(context.Background(), plan), 4)
	require.True(t, errors.Is(err, ErrTPMStateUnavailable))
}

func TestTPMWireFingerprintMatchesPrefixedBodyHash(t *testing.T) {
	body := []byte(`{"model":"gpt-5.4","input":"hello"}`)
	got := tpmWireFingerprint(42, "/v1/responses", body)
	sum := sha256.Sum256(append([]byte("42:/v1/responses:"), body...))
	require.Equal(t, hex.EncodeToString(sum[:]), got)
	require.NotEqual(t, got, tpmWireFingerprint(43, "/v1/responses", body))
	require.NotEqual(t, got, tpmWireFingerprint(42, "/v1/chat/completions", body))
}

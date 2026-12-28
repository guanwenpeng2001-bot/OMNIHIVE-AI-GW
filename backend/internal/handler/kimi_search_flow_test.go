//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	middleware2 "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestKimiSearchDispatchSchedulesAndForwards(t *testing.T) {
	for _, path := range []string{"/v1/tools/search", "/v1/tools/search_pro"} {
		t.Run(path, func(t *testing.T) {
			cfg := &config.Config{RunMode: config.RunModeSimple}
			billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billingCache.Stop)
			repository := &qianfanFlowAccountRepo{accounts: []service.Account{{
				ID: 12, Platform: service.PlatformKimi, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "kimi-fixture", "account_mode": "payg"},
			}}}
			upstream := &qianfanFlowUpstream{responder: func(request *http.Request) *http.Response {
				require.Equal(t, path, request.URL.Path)
				require.Equal(t, "Bearer kimi-fixture", request.Header.Get("Authorization"))
				return qianfanFlowJSON(http.StatusOK, `{"search_results":[]}`)
			}}
			gateway := service.ProvideOpenAIGatewayService(repository, nil, nil, nil, nil, nil, newQianfanHandlerCacheStub(), cfg, nil, nil,
				service.NewBillingService(cfg, nil), nil, billingCache, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, service.NewUsageSettlementService(&unlimitedTPMReceiptStub{}, nil, nil))
			concurrencyCache := &concurrencyCacheMock{
				acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
				acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
			}
			gatewayHandler := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(concurrencyCache), billingCache, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			router := gin.New()
			router.Use(securityAuditMediaTestMiddleware)
			router.Use(func(requestContext *gin.Context) {
				key, _ := middleware2.GetAPIKeyFromContext(requestContext)
				key.Group.Platform = service.PlatformKimi
			})
			dispatch := service.NewGatewayActionDispatch(service.GatewayActionHandlers{"kimi.search": gatewayHandler.KimiSearch})
			router.POST(path, service.GatewayActionRequirement, dispatch.Handler("search"))
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"text_query":"fixture"}`))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(recorder, request)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.JSONEq(t, `{"search_results":[]}`, recorder.Body.String())
			requests, _ := upstream.snapshot()
			require.Len(t, requests, 1)
		})
	}
}

// The rejection comes from the real plan's TPM reservation immediately before
// generationDo would call the upstream, not from a fake network error.
type kimiAdmissionReceiptStore struct {
	unlimitedTPMReceiptStub
	rejection error
	calls     int
}

func (s *kimiAdmissionReceiptStore) ReserveTPMAttempt(_ context.Context, _ service.TPMReservationCommand) (*service.TPMReservation, error) {
	s.calls++
	return nil, s.rejection
}

type kimiAdmissionJournal struct {
	entrypointJournal
	dispatchCalls int
}

func (s *kimiAdmissionJournal) Dispatch(ctx context.Context, ex journal.AdmittedExecution, n int, account int64) (journal.Attempt, error) {
	s.dispatchCalls++
	return s.entrypointJournal.Dispatch(ctx, ex, n, account)
}

func newKimiAdmissionFlow(t *testing.T, rejection error, store *kimiAdmissionJournal, reauthorize journal.Reauthorize, compositeBudget ...bool) (*gin.Engine, *qianfanFlowUpstream, *kimiAdmissionReceiptStore) {
	t.Helper()
	cfg := &config.Config{RunMode: config.RunModeSimple}
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	repository := &qianfanFlowAccountRepo{accounts: []service.Account{{
		ID: 12, Platform: service.PlatformKimi, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "kimi-fixture", "account_mode": "payg"},
	}}}
	upstream := &qianfanFlowUpstream{responder: func(*http.Request) *http.Response {
		return qianfanFlowJSON(http.StatusOK, `{"search_results":[]}`)
	}}
	receipts := &kimiAdmissionReceiptStore{rejection: rejection}
	gateway := service.ProvideOpenAIGatewayService(repository, nil, nil, nil, nil, nil, newQianfanHandlerCacheStub(), cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, service.NewUsageSettlementService(receipts, nil, nil))
	concurrency := &concurrencyCacheMock{
		acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
	}
	handler := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(concurrency), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	router := gin.New()
	router.Use(securityAuditMediaTestMiddleware)
	router.Use(func(c *gin.Context) {
		key, _ := middleware2.GetAPIKeyFromContext(c)
		key.Group.Platform = service.PlatformKimi
		if len(compositeBudget) > 0 && compositeBudget[0] {
			key.Group.Platform = service.PlatformComposite
			key.BudgetPolicy = service.APIKeyBudgetPolicy{Mode: service.APIKeyBudgetModeDuration, LimitUSD: 10, DurationSeconds: 3600}
			c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), service.PlatformKimi))
		}
		if store != nil {
			owner := scope.Authorized{WorkspaceID: 17, ProjectID: 2, ActorID: 7, KeyOwnerID: 7, KeyID: 9, FundingUserID: 7, Version: 1}
			ctx := journal.WithStore(scope.With(c.Request.Context(), owner), store)
			c.Request = c.Request.WithContext(journal.WithReauthorization(ctx, reauthorize))
		}
		c.Next()
	})
	for _, path := range []string{"/v1/tools/search", "/v1/tools/search_pro"} {
		router.POST(path, func(c *gin.Context) {
			if prepareGatewayDispatch(c) {
				handler.KimiSearch(c)
			}
		})
	}
	return router, upstream, receipts
}

func kimiAdmissionRequest(router *gin.Engine, path string, journaled bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"text_query":"fixture"}`))
	request.Header.Set("Content-Type", "application/json")
	if journaled {
		request.Header.Set("Idempotency-Key", "kimi-admission")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestKimiSearchDispatchTPMRejections(t *testing.T) {
	tests := []struct {
		name       string
		rejection  error
		wantStatus int
		wantCode   string
	}{
		{"key", &service.TPMLimitExceeded{Scope: service.TPMScopeAPIKey, ResetAt: time.Now().Add(time.Minute)}, http.StatusTooManyRequests, "API_KEY_TPM_EXCEEDED"},
		{"group", &service.TPMLimitExceeded{Scope: service.TPMScopeGroup, ResetAt: time.Now().Add(time.Minute)}, http.StatusTooManyRequests, "GROUP_TPM_EXCEEDED"},
		{"account", &service.TPMLimitExceeded{Scope: service.TPMScopeAccount, ResetAt: time.Now().Add(time.Minute)}, http.StatusTooManyRequests, "ACCOUNT_TPM_EXCEEDED"},
		{"estimate", service.ErrTPMEstimateUnavailable, http.StatusBadRequest, "TPM_ESTIMATE_UNAVAILABLE"},
		{"conflict", service.ErrTPMReservationConflict, http.StatusConflict, "TPM_RESERVATION_CONFLICT"},
		{"state", service.ErrTPMStateUnavailable, http.StatusServiceUnavailable, "TPM_STATE_UNAVAILABLE"},
	}
	for _, path := range []string{"/v1/tools/search", "/v1/tools/search_pro"} {
		for _, tt := range tests {
			t.Run(path+"/"+tt.name, func(t *testing.T) {
				router, upstream, receipts := newKimiAdmissionFlow(t, tt.rejection, nil, nil)
				response := kimiAdmissionRequest(router, path, false)
				require.Positive(t, receipts.calls, "rejection must occur at the real pre-send reservation")
				require.Equal(t, tt.wantStatus, response.Code, response.Body.String())
				require.Contains(t, response.Body.String(), tt.wantCode)
				if _, ok := tt.rejection.(*service.TPMLimitExceeded); ok {
					require.NotEmpty(t, response.Header().Get("Retry-After"))
				}
				requests, _ := upstream.snapshot()
				require.Empty(t, requests, "a local admission rejection must not send upstream")
			})
		}
	}
}

func TestKimiSearchDispatchJournalRejections(t *testing.T) {
	for _, path := range []string{"/v1/tools/search", "/v1/tools/search_pro"} {
		for _, rejectScope := range []bool{true, false} {
			name := "dispatch"
			if rejectScope {
				name = "scope"
			}
			t.Run(path+"/"+name, func(t *testing.T) {
				store := &kimiAdmissionJournal{}
				store.failDispatch = !rejectScope
				authorizations := 0
				router, upstream, receipts := newKimiAdmissionFlow(t, nil, store, func(context.Context, scope.Authorized, string) error {
					authorizations++
					if rejectScope {
						return journal.ErrScope
					}
					return nil
				})
				response := kimiAdmissionRequest(router, path, true)
				require.Positive(t, receipts.calls)
				require.Equal(t, 1, authorizations, "failure must happen during dispatch reauthorization")
				if rejectScope {
					require.Zero(t, store.dispatchCalls)
					require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
					require.Contains(t, response.Body.String(), "permission_error")
				} else {
					require.Equal(t, 1, store.dispatchCalls)
					require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
				}
				requests, _ := upstream.snapshot()
				require.Empty(t, requests, "journal rejection must precede the upstream send")
			})
		}
	}
}

func TestKimiSearchDispatchCompositePricingRejection(t *testing.T) {
	for _, path := range []string{"/v1/tools/search", "/v1/tools/search_pro"} {
		t.Run(path, func(t *testing.T) {
			store := &kimiAdmissionJournal{}
			authorizations := 0
			router, upstream, receipts := newKimiAdmissionFlow(t, nil, store, func(context.Context, scope.Authorized, string) error {
				authorizations++
				return nil
			}, true)
			response := kimiAdmissionRequest(router, path, true)
			require.Positive(t, receipts.calls)
			require.Zero(t, authorizations, "lane pricing must reject before dispatch reauthorization")
			require.Zero(t, store.dispatchCalls)
			require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
			require.Contains(t, response.Body.String(), "model_pricing_unavailable")
			requests, _ := upstream.snapshot()
			require.Empty(t, requests, "unpriced search must not send upstream")
		})
	}
}

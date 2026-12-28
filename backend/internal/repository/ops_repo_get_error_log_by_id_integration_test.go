//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGetErrorLogByID_APIKeyPrefixAndUpstreamStatus(t *testing.T) {
	ctx := context.Background()
	_, _ = integrationDB.ExecContext(ctx, "TRUNCATE ops_error_logs RESTART IDENTITY CASCADE")
	repo := NewOpsRepository(integrationDB).(*opsRepository)

	var plainID int64
	err := integrationDB.QueryRowContext(ctx, `
		INSERT INTO ops_error_logs (
			error_phase, error_type, severity, status_code, created_at
		) VALUES (
			'upstream', 'upstream_error', 'error', 500, NOW()
		) RETURNING id`,
	).Scan(&plainID)
	require.NoError(t, err)

	plain, err := repo.GetErrorLogByID(ctx, plainID)
	require.NoError(t, err)
	require.Empty(t, plain.APIKeyPrefix)

	validID, err := repo.InsertErrorLog(ctx, &service.OpsInsertErrorLogInput{
		ErrorPhase:   "request",
		ErrorType:    "api_error",
		Severity:     "error",
		StatusCode:   402,
		CreatedAt:    time.Now(),
		APIKeyPrefix: "sk-valid",
	})
	require.NoError(t, err)

	valid, err := repo.GetErrorLogByID(ctx, validID)
	require.NoError(t, err)
	require.Equal(t, "sk-valid", valid.APIKeyPrefix)

	zero := 0
	credentialFailureID, err := repo.InsertErrorLog(ctx, &service.OpsInsertErrorLogInput{
		ErrorPhase:         "account_auth",
		ErrorType:          "upstream_error",
		Severity:           "error",
		StatusCode:         503,
		UpstreamStatusCode: &zero,
		CreatedAt:          time.Now(),
	})
	require.NoError(t, err)

	credentialFailure, err := repo.GetErrorLogByID(ctx, credentialFailureID)
	require.NoError(t, err)
	require.NotNil(t, credentialFailure.UpstreamStatusCode)
	require.Zero(t, *credentialFailure.UpstreamStatusCode)
}

func TestOpsErrorFilterMatchesRequestedAndLegacyModels(t *testing.T) {
	const rows = `WITH errors(id, requested_model, model, user_id, status_code, upstream_status_code, error_type) AS (
		VALUES (1, 'public-id', 'private-id', 7, 422, NULL::int, 'api_error'),
		       (2, NULL, 'public-id', 7, 422, NULL, 'api_error'),
		       (3, '', 'public-id', 7, 422, NULL, 'api_error'),
		       (4, '   ', 'public-id', 7, 502, 422, 'api_error'),
		       (5, 'another-id', 'public-id', 7, 422, NULL, 'api_error'),
		       (6, 'public-id', 'public-id', 8, 422, NULL, 'api_error'),
		       (7, 'public-id', 'public-id', 7, 502, NULL, 'api_error'),
		       (8, E'\t ', 'public-id', 7, 422, NULL, 'api_error')
	) SELECT string_agg(e.id::text, ',' ORDER BY e.id) FROM errors e `
	owner := int64(7)
	for _, filter := range []*service.OpsErrorLogFilter{
		{View: "all", Model: "public-id", StatusCodes: []int{422}, UserID: &owner},
		{View: "all", Model: "UBLIC", ModelFuzzy: true, StatusCodes: []int{422}, UserID: &owner},
	} {
		where, args := buildOpsErrorLogsWhere(filter)
		var matched string
		require.NoError(t, integrationDB.QueryRowContext(t.Context(), rows+where, args...).Scan(&matched))
		require.Equal(t, "1,2,3,4,8", matched)
	}
}

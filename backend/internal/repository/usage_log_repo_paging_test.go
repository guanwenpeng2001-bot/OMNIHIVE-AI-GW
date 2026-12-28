//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestUsageLogCaptureListSnapshot(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	ctx := context.Background()

	mock.ExpectQuery("SELECT COALESCE\\(MAX\\(id\\), 0\\) FROM usage_logs$").
		WillReturnRows(sqlmock.NewRows([]string{"max_id"}).AddRow(int64(0)))
	mock.ExpectQuery("SELECT COALESCE\\(MAX\\(id\\), 0\\) FROM usage_logs WHERE api_key_id IN \\(SELECT id FROM api_keys WHERE workspace_id = 7\\)$").
		WillReturnRows(sqlmock.NewRows([]string{"max_id"}).AddRow(int64(12)))

	id, err := repo.CaptureListSnapshot(ctx)
	require.NoError(t, err)
	require.Zero(t, id)

	id, err = repo.CaptureListSnapshot(domain.WithWorkspaceScope(ctx, 7))
	require.NoError(t, err)
	require.Equal(t, int64(12), id)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageLogListSnapshotFiltersCountAndRows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		exact bool
		limit int
	}{
		{name: "fast total", limit: 3},
		{name: "exact total", exact: true, limit: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newSQLMock(t)
			repo := &usageLogRepository{sql: db}
			ctx := domain.WithWorkspaceScope(context.Background(), 7)
			start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
			end := start.AddDate(0, 0, 1)
			maxID := int64(12)
			filters := UsageLogFilters{StartTime: &start, EndTime: &end, PageMaxID: &maxID, ExactTotal: tc.exact}
			params := pagination.PaginationParams{Page: 2, PageSize: 2, SortBy: "model", SortOrder: "asc"}
			where := "WHERE api_key_id IN \\(SELECT id FROM api_keys WHERE workspace_id = 7\\) AND created_at >= \\$1 AND created_at < \\$2 AND id <= \\$3"

			if tc.exact {
				mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM usage_logs "+where).
					WithArgs(start, end, maxID).
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(2)))
			}
			mock.ExpectQuery("SELECT .* FROM usage_logs "+where+" ORDER BY COALESCE\\(NULLIF\\(TRIM\\(requested_model\\), ''\\), model\\) ASC, id ASC LIMIT \\$4 OFFSET \\$5").
				WithArgs(start, end, maxID, tc.limit, 2).
				WillReturnRows(sqlmock.NewRows([]string{"id"}))

			logs, page, err := repo.ListWithFilters(ctx, params, filters)
			require.NoError(t, err)
			require.Empty(t, logs)
			require.Equal(t, int64(2), page.Total)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

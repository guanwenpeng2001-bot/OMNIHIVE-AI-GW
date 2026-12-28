package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/pagination"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

type adminUsagePagingRepo struct {
	adminUsageRepoCapture
	captures int
}

func (r *adminUsagePagingRepo) CaptureListSnapshot(_ context.Context) (int64, error) {
	r.captures++
	return 9007199254740993, nil
}

func TestAdminUsageListSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name, query, snapshot string
		wantStatus, captures  int
		maxID                 *int64
	}{
		{name: "old API", query: "?page=2", wantStatus: http.StatusOK},
		{name: "new snapshot", query: "?snapshot=new&page=2", snapshot: "9007199254740993", wantStatus: http.StatusOK, captures: 1, maxID: usagePagingID(9007199254740993)},
		{name: "same snapshot", query: "?snapshot=9007199254740993&page=2", snapshot: "9007199254740993", wantStatus: http.StatusOK, maxID: usagePagingID(9007199254740993)},
		{name: "empty snapshot", query: "?snapshot=0&page=2", snapshot: "0", wantStatus: http.StatusOK, maxID: usagePagingID(0)},
		{name: "invalid snapshot", query: "?snapshot=-1", wantStatus: http.StatusBadRequest},
		{name: "overflow", query: "?snapshot=9223372036854775808", wantStatus: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &adminUsagePagingRepo{}
			router := gin.New()
			handler := NewUsageHandler(service.NewUsageService(repo, nil, nil, nil), nil, nil, nil)
			router.GET("/admin/usage", handler.List)

			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/admin/usage"+tc.query, nil))

			require.Equal(t, tc.wantStatus, res.Code)
			require.Equal(t, tc.captures, repo.captures)
			if res.Code != http.StatusOK {
				require.Equal(t, pagination.PaginationParams{}, repo.listParams)
				return
			}

			var body struct {
				Data struct {
					Items      []json.RawMessage `json:"items"`
					Page       int               `json:"page"`
					Pages      int               `json:"pages"`
					SnapshotID string            `json:"snapshot_id"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
			require.NotNil(t, body.Data.Items)
			require.Equal(t, 2, body.Data.Page)
			require.Equal(t, 1, body.Data.Pages)
			require.Equal(t, tc.snapshot, body.Data.SnapshotID)
			require.Equal(t, tc.maxID, repo.listFilters.PageMaxID)
		})
	}
}

func usagePagingID(id int64) *int64 {
	return &id
}

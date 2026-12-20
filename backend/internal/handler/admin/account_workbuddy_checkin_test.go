//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

type stubWorkBuddyAdminService struct {
	service.AdminService
	account *service.Account
	err     error
}

func (s *stubWorkBuddyAdminService) GetAccount(_ context.Context, _ int64) (*service.Account, error) {
	return s.account, s.err
}

func TestAccountHandlerWorkBuddyCheckin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/billing/meter/checkin-activity-status":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": false}})
		case "/v2/billing/meter/daily-checkin":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"credit": 50, "streak_days": 4}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	cfg := &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{
		Enabled: true, AllowInsecureHTTP: true, AllowPrivateHosts: true, UpstreamHosts: []string{u.Hostname()},
	}}}
	oauth := service.NewWorkBuddyOAuthService(cfg, nil)
	checkin := service.NewWorkBuddyCheckinService(nil, oauth, nil, nil, nil)
	acc := &service.Account{
		ID: 19, Name: "wb", Platform: service.PlatformWorkBuddy, Type: service.AccountTypeOAuth, Status: service.StatusActive,
		Credentials: map[string]any{"site": "cn", "base_url": srv.URL, "access_token": "tok", "uid": "u19"},
	}

	h := &AccountHandler{adminService: &stubWorkBuddyAdminService{account: acc}}
	h.SetWorkBuddyCheckinService(checkin)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/19/workbuddy-checkin", nil)
	c.Params = gin.Params{{Key: "id", Value: "19"}}

	h.WorkBuddyCheckin(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"outcome":"claimed"`)
	require.Contains(t, rec.Body.String(), `"credit":50`)
	require.Contains(t, rec.Body.String(), `"streak":4`)
}

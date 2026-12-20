//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type workBuddyCheckinRepoStub struct {
	AccountRepository
	accounts       []Account
	updatedExtra   map[int64]map[string]any
	lastUpdateCtx  context.Context
	updateExtraErr error
}

func (r *workBuddyCheckinRepoStub) ListByPlatform(_ context.Context, _ string) ([]Account, error) {
	return append([]Account(nil), r.accounts...), nil
}

func (r *workBuddyCheckinRepoStub) UpdateExtra(ctx context.Context, id int64, updates map[string]any) error {
	r.lastUpdateCtx = ctx
	if r.updatedExtra == nil {
		r.updatedExtra = map[int64]map[string]any{}
	}
	r.updatedExtra[id] = updates
	return r.updateExtraErr
}

func TestWorkBuddyCheckinUserAgentBySite(t *testing.T) {
	cnUA := workBuddyCheckinUserAgent(workBuddySiteFor(&Account{Credentials: map[string]any{"site": "cn"}}))
	require.Contains(t, cnUA, "WorkBuddy/"+workBuddyVersion)
	require.Contains(t, cnUA, "Chrome/"+workBuddyCheckinElectronChrom)
	require.Contains(t, cnUA, "Electron/"+workBuddyCheckinElectronVer)

	globalUA := workBuddyCheckinUserAgent(workBuddySiteFor(&Account{Credentials: map[string]any{"site": "global"}}))
	require.Contains(t, globalUA, "WorkBuddyAI/"+workBuddyAIVersion)
	require.Contains(t, globalUA, "workbuddy-ai/"+workBuddyAIVersion)
	require.Contains(t, globalUA, "Electron/"+workBuddyCheckinElectronVer)
}

func TestWorkBuddyCheckinClaimAndPersist(t *testing.T) {
	var seenUA string
	var statusCalls, dailyCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case workBuddyCheckinStatusPath:
			statusCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": false, "daily_credit": 50}})
		case workBuddyCheckinDailyPath:
			dailyCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"credit": 50, "streak_days": 7, "message": "Checked in"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	repo := &workBuddyCheckinRepoStub{}
	oauth := NewWorkBuddyOAuthService(wbConfig(srv.URL), nil)
	svc := NewWorkBuddyCheckinService(repo, oauth, nil, nil, nil)
	svc.now = func() time.Time { return time.Date(2026, 12, 21, 0, 15, 0, 0, svc.shanghaiLoc) }

	account := wbAccount("cn", srv.URL, AccountTypeOAuth)
	state, err := svc.CheckinAccount(context.Background(), account, "manual")
	require.NoError(t, err)
	require.Equal(t, WorkBuddyCheckinOutcomeClaimed, state.Outcome)
	require.Equal(t, 50, state.Credit)
	require.Equal(t, 7, state.Streak)
	require.Equal(t, "2026-12-21", state.Date)
	require.Equal(t, "manual", state.Trigger)
	require.Contains(t, seenUA, "Electron/"+workBuddyCheckinElectronVer)
	require.Equal(t, int32(1), statusCalls.Load())
	require.Equal(t, int32(1), dailyCalls.Load())
	require.Contains(t, repo.updatedExtra[account.ID], WorkBuddyCheckinStateExtraKey)
	require.Equal(t, AccountRuntimeIdentityKey(account), AccountRuntimeCacheSuffix(repo.lastUpdateCtx, account.ID))
}

func TestWorkBuddyCheckinAlreadyDoneAndCodes(t *testing.T) {
	t.Run("already checked in from status", func(t *testing.T) {
		var dailyCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == workBuddyCheckinStatusPath {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": true, "today_credit": 30}})
				return
			}
			dailyCalls.Add(1)
		}))
		defer srv.Close()

		svc := NewWorkBuddyCheckinService(&workBuddyCheckinRepoStub{}, NewWorkBuddyOAuthService(wbConfig(srv.URL), nil), nil, nil, nil)
		state, err := svc.CheckinAccount(context.Background(), wbAccount("cn", srv.URL, AccountTypeOAuth), "manual")
		require.NoError(t, err)
		require.Equal(t, WorkBuddyCheckinOutcomeDone, state.Outcome)
		require.Equal(t, 30, state.Credit)
		require.Zero(t, dailyCalls.Load())
	})

	for _, tc := range []struct {
		code int
		want string
	}{
		{1001, WorkBuddyCheckinOutcomeDone},
		{1002, WorkBuddyCheckinOutcomeIneligible},
		{1003, WorkBuddyCheckinOutcomeInactive},
	} {
		t.Run(tc.want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == workBuddyCheckinStatusPath {
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": false}})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": tc.code})
			}))
			defer srv.Close()

			svc := NewWorkBuddyCheckinService(&workBuddyCheckinRepoStub{}, NewWorkBuddyOAuthService(wbConfig(srv.URL), nil), nil, nil, nil)
			state, err := svc.CheckinAccount(context.Background(), wbAccount("cn", srv.URL, AccountTypeOAuth), "manual")
			require.NoError(t, err)
			require.Equal(t, tc.want, state.Outcome)
		})
	}
}

func TestWorkBuddyCheckinTransientRetryRechecksStatusBeforeResubmit(t *testing.T) {
	var statusCalls, dailyCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case workBuddyCheckinStatusPath:
			n := statusCalls.Add(1)
			// Second status check observes that the first check-in actually went through.
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": n >= 2, "today_credit": 40}})
		case workBuddyCheckinDailyPath:
			dailyCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 10000})
		}
	}))
	defer srv.Close()

	svc := NewWorkBuddyCheckinService(&workBuddyCheckinRepoStub{}, NewWorkBuddyOAuthService(wbConfig(srv.URL), nil), nil, nil, nil)
	svc.retryWaits = []time.Duration{0, 0}
	state, err := svc.CheckinAccount(context.Background(), wbAccount("cn", srv.URL, AccountTypeOAuth), "scheduled")
	require.NoError(t, err)
	require.Equal(t, WorkBuddyCheckinOutcomeDone, state.Outcome)
	require.Equal(t, 40, state.Credit)
	require.Equal(t, int32(2), statusCalls.Load())
	require.Equal(t, int32(1), dailyCalls.Load(), "must not resubmit daily-checkin once status reports already checked in")
}

func TestWorkBuddyCheckin401ProbesSummary(t *testing.T) {
	for _, tc := range []struct {
		name          string
		summaryStatus int
		wantOutcome   string
	}{
		{"summary ok means app-only ineligible", http.StatusOK, WorkBuddyCheckinOutcomeIneligible},
		{"summary 401 means session expired", http.StatusUnauthorized, WorkBuddyCheckinOutcomeFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == workBuddyCheckinSummaryPath {
					w.WriteHeader(tc.summaryStatus)
					if tc.summaryStatus == http.StatusOK {
						_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
					} else {
						_ = json.NewEncoder(w).Encode(map[string]any{"code": 401})
					}
					return
				}
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401})
			}))
			defer srv.Close()

			svc := NewWorkBuddyCheckinService(&workBuddyCheckinRepoStub{}, NewWorkBuddyOAuthService(wbConfig(srv.URL), nil), nil, nil, nil)
			state, err := svc.CheckinAccount(context.Background(), wbAccount("global", srv.URL, AccountTypeOAuth), "manual")
			require.NoError(t, err)
			require.Equal(t, tc.wantOutcome, state.Outcome)
		})
	}
}

func TestWorkBuddyCheckinScheduledRespectsOptInStaggerAndIdempotency(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case workBuddyCheckinStatusPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"active": true, "today_checked_in": false}})
		case workBuddyCheckinDailyPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"credit": 20, "streak_days": 2}})
		}
	}))
	defer srv.Close()

	optInDue := *wbAccount("cn", srv.URL, AccountTypeOAuth)
	optInDue.ID = 20 // stagger minute = 10
	optInDue.Extra = map[string]any{WorkBuddyAutoCheckinExtraKey: true}

	optOut := *wbAccount("cn", srv.URL, AccountTypeOAuth)
	optOut.ID = 21 // default false

	alreadyDone := *wbAccount("cn", srv.URL, AccountTypeOAuth)
	alreadyDone.ID = 22
	alreadyDone.Extra = map[string]any{
		WorkBuddyAutoCheckinExtraKey: true,
		WorkBuddyCheckinStateExtraKey: map[string]any{
			"date":             "2026-12-21",
			"outcome":          WorkBuddyCheckinOutcomeClaimed,
			"runtime_identity": AccountRuntimeIdentityKey(&alreadyDone),
		},
	}

	apiKeyAcc := *wbAccount("cn", srv.URL, AccountTypeAPIKey)
	apiKeyAcc.ID = 23
	apiKeyAcc.Extra = map[string]any{WorkBuddyAutoCheckinExtraKey: true}

	repo := &workBuddyCheckinRepoStub{accounts: []Account{optInDue, optOut, alreadyDone, apiKeyAcc}}
	svc := NewWorkBuddyCheckinService(repo, NewWorkBuddyOAuthService(wbConfig(srv.URL), nil), nil, nil, nil)

	// Before stagger window (00:05 Shanghai): no account runs.
	svc.now = func() time.Time { return time.Date(2026, 12, 21, 0, 5, 0, 0, svc.shanghaiLoc) }
	n, err := svc.RunScheduledCheckins(context.Background())
	require.NoError(t, err)
	require.Zero(t, n)
	require.Zero(t, hits.Load())

	// At 00:15 Shanghai: only optInDue runs.
	svc.now = func() time.Time { return time.Date(2026, 12, 21, 0, 15, 0, 0, svc.shanghaiLoc) }
	n, err = svc.RunScheduledCheckins(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Contains(t, repo.updatedExtra, int64(20))
	require.NotContains(t, repo.updatedExtra, int64(21))
	require.NotContains(t, repo.updatedExtra, int64(22))
	require.NotContains(t, repo.updatedExtra, int64(23))

	// normalizeWorkBuddyAutoCheckinExtra rejects enabling on non-OAuth / non-WorkBuddy.
	require.Error(t, normalizeWorkBuddyAutoCheckinExtra(PlatformWorkBuddy, AccountTypeAPIKey, map[string]any{WorkBuddyAutoCheckinExtraKey: true}))
	require.Error(t, normalizeWorkBuddyAutoCheckinExtra(PlatformOpenAI, AccountTypeOAuth, map[string]any{WorkBuddyAutoCheckinExtraKey: true}))
	require.NoError(t, normalizeWorkBuddyAutoCheckinExtra(PlatformWorkBuddy, AccountTypeOAuth, map[string]any{WorkBuddyAutoCheckinExtraKey: true}))
}

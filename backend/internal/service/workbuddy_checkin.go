package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	infraerrors "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/errors"
)

const (
	WorkBuddyAutoCheckinExtraKey  = "workbuddy_auto_checkin"
	WorkBuddyCheckinStateExtraKey = "workbuddy_checkin_state"

	workBuddyCheckinLockKey       = "workbuddy:daily_checkin"
	workBuddyCheckinStatusPath    = "/v2/billing/meter/checkin-activity-status"
	workBuddyCheckinDailyPath     = "/v2/billing/meter/daily-checkin"
	workBuddyCheckinSummaryPath   = "/billing/meter/get-user-resource-summary"
	workBuddyCheckinElectronChrom = "138.0.7204.251"
	workBuddyCheckinElectronVer   = "37.10.3"
	workBuddyCheckinTickInterval  = 10 * time.Minute
	workBuddyCheckinStartupDelay  = 30 * time.Second
	workBuddyCheckinFailCooldown  = 2 * time.Hour

	WorkBuddyCheckinOutcomeClaimed    = "claimed"
	WorkBuddyCheckinOutcomeDone       = "done"
	WorkBuddyCheckinOutcomeInactive   = "inactive"
	WorkBuddyCheckinOutcomeIneligible = "ineligible"
	WorkBuddyCheckinOutcomeFailed     = "failed"
)

var ErrWorkBuddyCheckinUnavailable = infraerrors.ServiceUnavailable(
	"WORKBUDDY_CHECKIN_UNAVAILABLE",
	"WorkBuddy check-in service is not configured",
)

// WorkBuddyCheckinState records the latest daily check-in outcome for one
// WorkBuddy OAuth account. Persisted in Account.Extra under WorkBuddyCheckinStateExtraKey.
type WorkBuddyCheckinState struct {
	Date            string `json:"date"`
	Outcome         string `json:"outcome"`
	Credit          int    `json:"credit,omitempty"`
	Streak          int    `json:"streak,omitempty"`
	Message         string `json:"message,omitempty"`
	CheckedAt       string `json:"checked_at"`
	Trigger         string `json:"trigger,omitempty"`
	RuntimeIdentity string `json:"runtime_identity,omitempty"`
}

func (a *Account) WorkBuddyAutoCheckinEnabled() bool {
	if a == nil || a.Platform != PlatformWorkBuddy || a.Type != AccountTypeOAuth || a.Extra == nil {
		return false
	}
	enabled, ok := a.Extra[WorkBuddyAutoCheckinExtraKey].(bool)
	return ok && enabled
}

func normalizeWorkBuddyAutoCheckinExtra(platform, accountType string, extra map[string]any) error {
	if extra == nil {
		return nil
	}
	raw, exists := extra[WorkBuddyAutoCheckinExtraKey]
	if !exists || raw == nil {
		delete(extra, WorkBuddyAutoCheckinExtraKey)
		return nil
	}
	enabled, ok := raw.(bool)
	if !ok {
		return infraerrors.BadRequest("INVALID_WORKBUDDY_AUTO_CHECKIN", "workbuddy_auto_checkin must be a boolean")
	}
	if !enabled {
		delete(extra, WorkBuddyAutoCheckinExtraKey)
		return nil
	}
	if platform != PlatformWorkBuddy || accountType != AccountTypeOAuth {
		return infraerrors.BadRequest("WORKBUDDY_AUTO_CHECKIN_UNSUPPORTED", "workbuddy_auto_checkin is only supported for WorkBuddy OAuth accounts")
	}
	extra[WorkBuddyAutoCheckinExtraKey] = true
	return nil
}

func workBuddyCheckinUserAgent(site workBuddySite) string {
	app := workBuddyVersion
	electronName := "WorkBuddy"
	if site.ID == "global" {
		app = workBuddyAIVersion
		electronName = "WorkBuddyAI"
	}
	names := electronName + "/" + app
	if !strings.EqualFold(electronName, site.AppName) && site.AppName != "" {
		names += " " + site.AppName + "/" + app
	}
	return fmt.Sprintf(
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) %s Chrome/%s Electron/%s Safari/537.36",
		names,
		workBuddyCheckinElectronChrom,
		workBuddyCheckinElectronVer,
	)
}

func loadWorkBuddyCheckinState(account *Account) (*WorkBuddyCheckinState, bool) {
	if account == nil || account.Extra == nil {
		return nil, false
	}
	raw, ok := account.Extra[WorkBuddyCheckinStateExtraKey]
	if !ok || raw == nil {
		return nil, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	var state WorkBuddyCheckinState
	if err := json.Unmarshal(b, &state); err != nil {
		return nil, false
	}
	return &state, true
}

func workBuddyShanghaiLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || loc == nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

type WorkBuddyCheckinService struct {
	accountRepo AccountRepository
	oauth       *WorkBuddyOAuthService
	refreshAPI  *OAuthRefreshAPI
	lockCache   LeaderLockCache
	db          *sql.DB
	shanghaiLoc *time.Location
	now         func() time.Time
	sleep       func(context.Context, time.Duration) error
	retryWaits  []time.Duration

	mu           sync.Mutex
	started      bool
	stopped      bool
	parentCtx    context.Context
	parentCancel context.CancelFunc
	wg           sync.WaitGroup
}

func NewWorkBuddyCheckinService(
	accountRepo AccountRepository,
	oauth *WorkBuddyOAuthService,
	refreshAPI *OAuthRefreshAPI,
	lockCache LeaderLockCache,
	db *sql.DB,
) *WorkBuddyCheckinService {
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkBuddyCheckinService{
		accountRepo: accountRepo,
		oauth:       oauth,
		refreshAPI:  refreshAPI,
		lockCache:   lockCache,
		db:          db,
		shanghaiLoc: workBuddyShanghaiLocation(),
		now:         time.Now,
		sleep: func(ctx context.Context, d time.Duration) error {
			if d <= 0 {
				return nil
			}
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
		retryWaits:   []time.Duration{2 * time.Second, 4 * time.Second},
		parentCtx:    ctx,
		parentCancel: cancel,
	}
}

func (s *WorkBuddyCheckinService) Start() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.runLoop()
}

func (s *WorkBuddyCheckinService) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.parentCancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *WorkBuddyCheckinService) runLoop() {
	defer s.wg.Done()
	startupTimer := time.NewTimer(workBuddyCheckinStartupDelay)
	defer startupTimer.Stop()
	select {
	case <-s.parentCtx.Done():
		return
	case <-startupTimer.C:
		s.runScheduledPass(s.parentCtx)
	}
	ticker := time.NewTicker(workBuddyCheckinTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.parentCtx.Done():
			return
		case <-ticker.C:
			s.runScheduledPass(s.parentCtx)
		}
	}
}

func (s *WorkBuddyCheckinService) runScheduledPass(ctx context.Context) {
	owner := uuid.NewString()
	release, acquired := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, workBuddyCheckinLockKey, owner, workBuddyCheckinTickInterval)
	if !acquired {
		return
	}
	defer release()
	if _, err := s.RunScheduledCheckins(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("WorkBuddy scheduled check-in pass failed", "error", err)
	}
}

// RunScheduledCheckins evaluates all active WorkBuddy OAuth accounts that opted
// into automatic daily check-in and checks in any eligible account due for today.
func (s *WorkBuddyCheckinService) RunScheduledCheckins(ctx context.Context) (int, error) {
	if s == nil || s.accountRepo == nil || s.oauth == nil {
		return 0, ErrWorkBuddyCheckinUnavailable
	}
	adminCtx := domain.WithWorkspaceAdministration(ctx)
	accounts, err := s.accountRepo.ListByPlatform(adminCtx, PlatformWorkBuddy)
	if err != nil {
		return 0, err
	}
	now := s.now()
	shanghaiNow := now.In(s.shanghaiLoc)
	today := shanghaiNow.Format("2006-01-02")
	processed := 0
	for i := range accounts {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		account := accounts[i]
		if account.Status != StatusActive || !account.WorkBuddyAutoCheckinEnabled() {
			continue
		}
		if !workBuddyCheckinDueForAccount(account, shanghaiNow, today) {
			continue
		}
		acctCtx, cancel := context.WithTimeout(adminCtx, 45*time.Second)
		_, checkErr := s.CheckinAccount(acctCtx, &account, "scheduled")
		cancel()
		processed++
		if checkErr != nil {
			slog.Warn("WorkBuddy scheduled check-in failed for account", "account_id", account.ID, "error", checkErr)
		}
	}
	return processed, nil
}

func workBuddyCheckinDueForAccount(account Account, shanghaiNow time.Time, today string) bool {
	// Spread daily check-ins across 00:10..00:29 Asia/Shanghai; later hours catch up after restarts.
	staggerMinute := 10 + int(account.ID%20)
	if shanghaiNow.Hour() == 0 && shanghaiNow.Minute() < staggerMinute {
		return false
	}
	state, ok := loadWorkBuddyCheckinState(&account)
	if !ok || state.Date != today {
		return true
	}
	if state.RuntimeIdentity != "" && state.RuntimeIdentity != AccountRuntimeIdentityKey(&account) {
		return true
	}
	switch state.Outcome {
	case WorkBuddyCheckinOutcomeClaimed, WorkBuddyCheckinOutcomeDone, WorkBuddyCheckinOutcomeInactive, WorkBuddyCheckinOutcomeIneligible:
		return false
	case WorkBuddyCheckinOutcomeFailed:
		if checkedAt := workBuddyTime(state.CheckedAt); checkedAt != nil && shanghaiNow.Sub(*checkedAt) < workBuddyCheckinFailCooldown {
			return false
		}
		return true
	default:
		return true
	}
}

// CheckinAccount executes the WorkBuddy daily check-in flow for one account and
// persists the bounded outcome into Account.Extra.
func (s *WorkBuddyCheckinService) CheckinAccount(ctx context.Context, account *Account, trigger string) (*WorkBuddyCheckinState, error) {
	if s == nil || s.oauth == nil {
		return nil, ErrWorkBuddyCheckinUnavailable
	}
	if account == nil || account.Platform != PlatformWorkBuddy {
		return nil, infraerrors.BadRequest("WORKBUDDY_CHECKIN_INVALID_ACCOUNT", "Check-in is only supported for WorkBuddy accounts")
	}
	if trigger == "" {
		trigger = "manual"
	}
	now := s.now()
	today := now.In(s.shanghaiLoc).Format("2006-01-02")
	state := &WorkBuddyCheckinState{
		Date:            today,
		CheckedAt:       now.UTC().Format(time.RFC3339),
		Trigger:         trigger,
		RuntimeIdentity: AccountRuntimeIdentityKey(account),
	}

	if account.Type != AccountTypeOAuth {
		state.Outcome = WorkBuddyCheckinOutcomeIneligible
		state.Message = "Check-in requires a signed-in WorkBuddy OAuth account"
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}

	// Coordinate token refresh through OAuthRefreshAPI so we never race with
	// background or request-path refreshes.
	refreshedOnce := false
	if s.refreshAPI != nil {
		refresher := NewWorkBuddyTokenRefresher(s.oauth)
		if refresher.CanRefresh(account) && refresher.NeedsRefresh(account, 10*time.Minute) {
			if res, err := s.refreshAPI.RefreshIfNeeded(ctx, account, refresher, 10*time.Minute); err == nil && res != nil && res.Account != nil {
				account = res.Account
				state.RuntimeIdentity = AccountRuntimeIdentityKey(account)
				refreshedOnce = res.Refreshed
			}
		}
	}

	if workBuddyToken(account) == "" {
		state.Outcome = WorkBuddyCheckinOutcomeFailed
		state.Message = "WorkBuddy OAuth credential is missing; please re-authorize"
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}

	proxy, err := account.EgressProxyURL(ctx)
	if err != nil {
		state.Outcome = WorkBuddyCheckinOutcomeFailed
		state.Message = "WorkBuddy proxy unavailable"
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}

	headers := http.Header{"User-Agent": []string{workBuddyCheckinUserAgent(workBuddySiteFor(account))}}

	// Step 1: Query today's check-in activity status.
	statusData, err := s.oauth.call(ctx, account, proxy, http.MethodPost, workBuddyCheckinStatusPath, map[string]any{}, headers)
	if err != nil {
		var apiErr *workBuddyAPIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized && !refreshedOnce && s.refreshAPI != nil {
			refresher := NewWorkBuddyTokenRefresher(s.oauth)
			if refresher.CanRefresh(account) {
				if res, refErr := s.refreshAPI.RefreshIfNeeded(ctx, account, refresher, 365*24*time.Hour); refErr == nil && res != nil && res.Account != nil {
					account = res.Account
					state.RuntimeIdentity = AccountRuntimeIdentityKey(account)
					refreshedOnce = true
					statusData, err = s.oauth.call(ctx, account, proxy, http.MethodPost, workBuddyCheckinStatusPath, map[string]any{}, headers)
				}
			}
		}
	}
	if err != nil {
		s.classifyCheckinError(ctx, account, proxy, err, state)
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}

	active, alreadyCheckedIn, statusCredit := parseWorkBuddyCheckinStatus(statusData)
	if !active {
		state.Outcome = WorkBuddyCheckinOutcomeInactive
		state.Message = "No active check-in activity"
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}
	if alreadyCheckedIn {
		state.Outcome = WorkBuddyCheckinOutcomeDone
		state.Credit = statusCredit
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}

	// Step 2: Submit daily check-in with bounded transient retries. Re-check
	// status before retrying to avoid duplicate submissions.
	for attempt := 0; ; attempt++ {
		gotData, err := s.oauth.call(ctx, account, proxy, http.MethodPost, workBuddyCheckinDailyPath, map[string]any{}, headers)
		if err == nil {
			credit, streak, msg := parseWorkBuddyDailyCheckin(gotData)
			state.Outcome = WorkBuddyCheckinOutcomeClaimed
			state.Credit = credit
			state.Streak = streak
			state.Message = msg
			s.persistCheckinState(ctx, account, state)
			return state, nil
		}
		var apiErr *workBuddyAPIError
		transient := errors.As(err, &apiErr) && (apiErr.Status >= 500 || apiErr.Code == 10000)
		if transient && attempt < len(s.retryWaits) {
			if sleepErr := s.sleep(ctx, s.retryWaits[attempt]); sleepErr != nil {
				state.Outcome = WorkBuddyCheckinOutcomeFailed
				state.Message = "Check-in canceled"
				return state, sleepErr
			}
			// Re-verify activity status before retrying so we never double-claim.
			if recheckData, recheckErr := s.oauth.call(ctx, account, proxy, http.MethodPost, workBuddyCheckinStatusPath, map[string]any{}, headers); recheckErr == nil {
				_, doneNow, doneCredit := parseWorkBuddyCheckinStatus(recheckData)
				if doneNow {
					state.Outcome = WorkBuddyCheckinOutcomeDone
					state.Credit = doneCredit
					s.persistCheckinState(ctx, account, state)
					return state, nil
				}
			}
			continue
		}
		s.classifyCheckinError(ctx, account, proxy, err, state)
		s.persistCheckinState(ctx, account, state)
		return state, nil
	}
}

func (s *WorkBuddyCheckinService) classifyCheckinError(ctx context.Context, account *Account, proxy string, err error, state *WorkBuddyCheckinState) {
	var apiErr *workBuddyAPIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case 1001:
			state.Outcome = WorkBuddyCheckinOutcomeDone
			return
		case 1002:
			state.Outcome = WorkBuddyCheckinOutcomeIneligible
			state.Message = "Account is not eligible for check-in (code 1002)"
			return
		case 1003:
			state.Outcome = WorkBuddyCheckinOutcomeInactive
			state.Message = "No active check-in activity (code 1003)"
			return
		}
		if apiErr.Status == http.StatusUnauthorized {
			// Probe resource summary with default UA to distinguish an app-only
			// check-in restriction from an expired login session.
			if _, probeErr := s.oauth.call(ctx, account, proxy, http.MethodPost, workBuddyCheckinSummaryPath, map[string]any{}, nil); probeErr == nil {
				state.Outcome = WorkBuddyCheckinOutcomeIneligible
				state.Message = "This site requires the native WorkBuddy app for check-in"
				return
			}
			state.Outcome = WorkBuddyCheckinOutcomeFailed
			state.Message = "WorkBuddy session expired; please re-authorize"
			return
		}
		state.Outcome = WorkBuddyCheckinOutcomeFailed
		state.Message = fmt.Sprintf("WorkBuddy check-in rejected (HTTP %d, code %d)", apiErr.Status, apiErr.Code)
		return
	}
	state.Outcome = WorkBuddyCheckinOutcomeFailed
	state.Message = "WorkBuddy check-in request failed"
}

func (s *WorkBuddyCheckinService) persistCheckinState(ctx context.Context, account *Account, state *WorkBuddyCheckinState) {
	if s == nil || s.accountRepo == nil || account == nil || account.ID <= 0 || state == nil {
		return
	}
	updateCtx := WithAccountRuntimeIdentity(ctx, account)
	if err := s.accountRepo.UpdateExtra(updateCtx, account.ID, map[string]any{
		WorkBuddyCheckinStateExtraKey: state,
	}); err != nil {
		slog.Warn("WorkBuddy check-in state persistence failed", "account_id", account.ID, "error", err)
	}
}

func parseWorkBuddyCheckinStatus(raw json.RawMessage) (active bool, todayCheckedIn bool, credit int) {
	var payload struct {
		Active          bool    `json:"active"`
		TodayCheckedIn  bool    `json:"today_checked_in"`
		TodayCheckedInC bool    `json:"todayCheckedIn"`
		TodayCredit     float64 `json:"today_credit"`
		DailyCredit     float64 `json:"daily_credit"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return false, false, 0
	}
	c := int(payload.TodayCredit)
	if c <= 0 {
		c = int(payload.DailyCredit)
	}
	if c < 0 {
		c = 0
	}
	return payload.Active, payload.TodayCheckedIn || payload.TodayCheckedInC, c
}

func parseWorkBuddyDailyCheckin(raw json.RawMessage) (credit int, streak int, message string) {
	var payload struct {
		Credit     float64 `json:"credit"`
		StreakDays float64 `json:"streak_days"`
		Message    string  `json:"message"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return 0, 0, ""
	}
	credit = max(0, int(payload.Credit))
	streak = max(0, int(payload.StreakDays))
	msg := strings.TrimSpace(payload.Message)
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return credit, streak, msg
}

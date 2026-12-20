package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
)

// AccountModelCatalogLocker excludes apply calls across server instances.
// Preview deliberately does not acquire this lock or mutate persistent state.
type AccountModelCatalogLocker interface {
	TryLockAccountModelCatalog(context.Context, int64) (func(), error)
}

const defaultModelCatalogRefreshInterval = 6 * time.Hour

type catalogScheduledRefreshKey struct{}

type catalogScheduledRefresh struct {
	periodic bool
	interval time.Duration
}

// Only invalidated catalogs need to be loaded when periodic refresh is off.
type invalidatedModelCatalogLister interface {
	ListActiveWithInvalidatedModelCatalog(context.Context) ([]Account, error)
}

type accountModelCatalogAttemptRecorder interface {
	RecordAccountModelCatalogCommitFailure(context.Context, int64, AccountModelCatalogBaseline, string, string) error
}

func (s *AccountTestService) recordCatalogCommitFailure(ctx context.Context, id int64, baseline AccountModelCatalogBaseline, previousAttempt, attemptedAt string) {
	recorder, ok := s.accountRepo.(accountModelCatalogAttemptRecorder)
	if !ok {
		return
	}
	// A discovery deadline can also expire during commit. Bound this separate
	// write and let the repository CAS arbitrate if the advisory lock was lost.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := recorder.RecordAccountModelCatalogCommitFailure(ctx, id, baseline, previousAttempt, attemptedAt); err != nil {
		logger.LegacyPrintf("service.model_catalog_refresh", "account=%d commit_failure_attempt_write_failed", id)
	}
}

// ModelCatalogFreshness reports age without removing published members.
func (account *Account) ModelCatalogFreshness(now time.Time) (staleness, lastSuccess string) {
	state := account.ModelCatalogState()
	snapshot := account.GetUpstreamModelCatalog()
	if snapshot == nil || snapshot.IdentityRevision != state.IdentityRevision {
		return "unknown", ""
	}
	lastSuccess = state.LastSuccessAt
	if lastSuccess == "" {
		lastSuccess = snapshot.ObservedAt
	}
	observed, err := time.Parse(time.RFC3339Nano, lastSuccess)
	if err != nil {
		return "unknown", ""
	}
	if now.Sub(observed) > 24*time.Hour && (state.Result == "failed" || state.Result == "credentials_invalid") {
		return "stale", lastSuccess
	}
	return "fresh", lastSuccess
}

func accountCatalogScheduledRefreshDue(account *Account, now time.Time, periodic bool) bool {
	return accountCatalogScheduledRefreshDueWithInterval(account, now, periodic, defaultModelCatalogRefreshInterval)
}

func accountCatalogScheduledRefreshDueWithInterval(account *Account, now time.Time, periodic bool, baseInterval time.Duration) bool {
	if account == nil || account.Status != StatusActive {
		return false
	}
	if baseInterval <= 0 {
		baseInterval = defaultModelCatalogRefreshInterval
	}
	state := account.ModelCatalogState()
	snapshot := account.GetUpstreamModelCatalog()
	snapshotIdentity := int64(0)
	if snapshot != nil {
		snapshotIdentity = snapshot.IdentityRevision
	}
	invalidated := snapshotIdentity != state.IdentityRevision
	if invalidated && (state.AttemptedIdentityRevision == nil || *state.AttemptedIdentityRevision != state.IdentityRevision) {
		return true
	}
	// Newly created accounts without an initial catalog snapshot are discovered on
	// the next tick once periodic refresh is enabled.
	if periodic && snapshot == nil && state.AttemptedAt == "" {
		return true
	}
	if !invalidated && !periodic {
		return false
	}
	latest := state.AttemptedAt
	if latest == "" && snapshot != nil {
		latest = snapshot.ObservedAt
	}
	at, err := time.Parse(time.RFC3339Nano, latest)
	// Stable per-account jitter spreads work across replicas while staying bounded
	// relative to the configured refresh interval.
	maxJitter := min(15*time.Minute, baseInterval/4)
	jitterSeconds := int64(maxJitter / time.Second)
	var jitter time.Duration
	if jitterSeconds > 0 {
		span := jitterSeconds*2 + 1
		jitter = time.Duration((account.ID*2654435761)%span-jitterSeconds) * time.Second
	}
	interval := baseInterval + jitter
	return err != nil || !now.Before(at.Add(interval))
}

func (s *ScheduledTestRunnerService) runCatalogRefresh() {
	if s.accountTestSvc == nil || !s.catalogRefreshMu.TryLock() {
		return
	}
	defer s.catalogRefreshMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s.refreshDueCatalogs(ctx, time.Now())
}

func (s *ScheduledTestRunnerService) runVendorCatalogRefresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s.vendorCatalogSyncSvc.MaybeRunScheduled(ctx, time.Now(), s.catalogRefreshInterval)
}

func (s *ScheduledTestRunnerService) refreshDueCatalogs(ctx context.Context, now time.Time) {
	repo := s.accountTestSvc.accountRepo
	list := repo.ListActive
	if invalidated, ok := repo.(invalidatedModelCatalogLister); ok && !s.catalogRefreshEnabled {
		list = invalidated.ListActiveWithInvalidatedModelCatalog
	}
	accounts, err := list(ctx)
	if err != nil {
		logger.LegacyPrintf("service.model_catalog_refresh", "list accounts failed: %v", err)
		return
	}
	// Discovery holds one transaction connection and CAS needs another.
	workers := 2
	if s.cfg != nil && s.cfg.Database.MaxOpenConns > 0 {
		workers = min(workers, s.cfg.Database.MaxOpenConns/2)
	}
	if workers == 0 {
		return
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range accounts {
		account := &accounts[i]
		if !accountCatalogScheduledRefreshDueWithInterval(account, now, s.catalogRefreshEnabled, s.catalogRefreshInterval) {
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func(account *Account) {
			defer wg.Done()
			defer func() { <-sem }()
			refresh := catalogScheduledRefresh{periodic: s.catalogRefreshEnabled, interval: s.catalogRefreshInterval}
			attemptCtx := context.WithValue(ctx, catalogScheduledRefreshKey{}, refresh)
			_, err := s.accountTestSvc.ApplyAccountModelCatalog(attemptCtx, account, nil)
			if err != nil && !errors.Is(err, ErrAccountModelCatalogConflict) {
				staleness, _ := account.ModelCatalogFreshness(time.Now())
				// Log only a stable error code, never upstream responses or credentials.
				logger.LegacyPrintf("service.model_catalog_refresh", "account=%d refresh_failed previous_staleness=%s", account.ID, staleness)
			}
		}(account)
	}
}

// Bound both manual and scheduled apply before either pins an advisory-lock
// connection. At most half the configured pool can be held by discovery, leaving
// connections for reload/CAS and ordinary queries. A one-connection pool cannot
// perform apply with a transaction-scoped lock.
func (s *AccountTestService) acquireCatalogApplyBudget(ctx context.Context) (func(), error) {
	s.catalogApplyOnce.Do(func() {
		workers := 2
		if s.cfg != nil && s.cfg.Database.MaxOpenConns > 0 {
			workers = min(workers, s.cfg.Database.MaxOpenConns/2)
		}
		s.catalogApplyBudget = make(chan struct{}, workers)
	})
	if cap(s.catalogApplyBudget) == 0 {
		return nil, newUpstreamModelSyncConfigError("Account model catalog apply requires at least two database connections", nil)
	}
	select {
	case s.catalogApplyBudget <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-s.catalogApplyBudget
			return nil, err
		}
		return func() { <-s.catalogApplyBudget }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

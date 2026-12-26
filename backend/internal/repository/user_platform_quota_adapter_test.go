//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

type fakeRepoForAdapter struct {
	initialRecords     []UserPlatformQuotaRecord
	upsertCalledWith   []UserPlatformQuotaRecord
	upsertCalledUserID int64
	upsertErr          error
	resetCalledWith    [4]any // userID, platform, window, newStart
	resetErr           error
}

func (f *fakeRepoForAdapter) BulkInsertInitial(_ context.Context, records []UserPlatformQuotaRecord) error {
	f.initialRecords = records
	return nil
}
func (f *fakeRepoForAdapter) GetByUserPlatform(_ context.Context, _ int64, _ string) (*UserPlatformQuotaRecord, error) {
	return nil, nil
}
func (f *fakeRepoForAdapter) ListByUser(_ context.Context, _ int64) ([]UserPlatformQuotaRecord, error) {
	return nil, nil
}
func (f *fakeRepoForAdapter) IncrementUsageWithReset(_ context.Context, _ int64, _ string, _ float64, _ time.Time) error {
	return nil
}
func (f *fakeRepoForAdapter) ResetExpiredWindow(_ context.Context, userID int64, platform string, window string, newStart time.Time) error {
	f.resetCalledWith = [4]any{userID, platform, window, newStart}
	return f.resetErr
}
func (f *fakeRepoForAdapter) UpsertForUser(_ context.Context, userID int64, records []UserPlatformQuotaRecord) error {
	f.upsertCalledUserID = userID
	f.upsertCalledWith = records
	return f.upsertErr
}
func (f *fakeRepoForAdapter) BatchSnapshotUsage(_ context.Context, _ []UserPlatformQuotaSnapshot, _ time.Time) error {
	return nil
}

func TestGenericAdapter_UpsertForUser_ForwardsRecords(t *testing.T) {
	fake := &fakeRepoForAdapter{}
	adapter := NewUserPlatformQuotaServiceAdapter(fake)

	err := adapter.UpsertForUser(context.Background(), 42, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if fake.upsertCalledUserID != 42 {
		t.Errorf("forwarded userID = %d, want 42", fake.upsertCalledUserID)
	}
}

func TestGenericAdapter_UpsertForUser_PropagatesError(t *testing.T) {
	wantErr := errors.New("boom")
	fake := &fakeRepoForAdapter{upsertErr: wantErr}
	adapter := NewUserPlatformQuotaServiceAdapter(fake)

	err := adapter.UpsertForUser(context.Background(), 1, nil)
	if !errors.Is(err, wantErr) {
		t.Errorf("expected %v, got %v", wantErr, err)
	}
}

func TestGenericAdapter_ResetExpiredWindow_ForwardsAllParams(t *testing.T) {
	fake := &fakeRepoForAdapter{}
	adapter := NewUserPlatformQuotaServiceAdapter(fake)

	now := time.Date(2026, 5, 23, 10, 0, 0, 0, time.UTC)
	if err := adapter.ResetExpiredWindow(context.Background(), 7, "openai", "weekly", now); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if fake.resetCalledWith[0].(int64) != 7 ||
		fake.resetCalledWith[1].(string) != "openai" ||
		fake.resetCalledWith[2].(string) != "weekly" ||
		!fake.resetCalledWith[3].(time.Time).Equal(now) {
		t.Errorf("forwarded params mismatch: %+v", fake.resetCalledWith)
	}
}

func TestGenericAdapter_ResetExpiredWindow_PropagatesError(t *testing.T) {
	wantErr := errors.New("not found")
	fake := &fakeRepoForAdapter{resetErr: wantErr}
	adapter := NewUserPlatformQuotaServiceAdapter(fake)

	err := adapter.ResetExpiredWindow(context.Background(), 1, "a", "daily", time.Now())
	if !errors.Is(err, wantErr) {
		t.Errorf("expected %v, got %v", wantErr, err)
	}
}

func TestGenericAdapter_OptionalEventConsumer(t *testing.T) {
	type consumer interface {
		ConsumeQuotaEvents(context.Context, int, func(context.Context, int64, string) error) (int, error)
	}
	_, available := NewUserPlatformQuotaServiceAdapter(&userPlatformQuotaRepository{}).(consumer)
	require.True(t, available)
	_, available = NewUserPlatformQuotaServiceAdapter(&fakeRepoForAdapter{}).(consumer)
	require.False(t, available)
}

func TestGenericAdapter_InitialLimitsAndWindowReset(t *testing.T) {
	fake := &fakeRepoForAdapter{resetErr: ErrUserPlatformQuotaNotFound}
	adapter := NewUserPlatformQuotaServiceAdapter(fake)
	limit := 12.0
	start := time.Now()
	record := service.UserPlatformQuotaRecord{
		UserID: 42, Platform: "openai", DailyLimitUSD: &limit, DailyUsageUSD: 1, DailyWindowStart: &start,
	}
	require.NoError(t, adapter.BulkInsertInitial(t.Context(), []service.UserPlatformQuotaRecord{record}))
	require.Equal(t, []UserPlatformQuotaRecord{{UserID: 42, Platform: "openai", DailyLimitUSD: &limit}}, fake.initialRecords)
	require.NoError(t, adapter.UpsertForUser(t.Context(), 42, []service.UserPlatformQuotaRecord{record}))
	require.Equal(t, []UserPlatformQuotaRecord{UserPlatformQuotaRecord(record)}, fake.upsertCalledWith)
	err := adapter.ResetExpiredWindow(t.Context(), 42, "openai", "daily", start)
	require.ErrorIs(t, err, service.ErrUserPlatformQuotaNotFound)
	require.ErrorIs(t, err, ErrUserPlatformQuotaNotFound)
}

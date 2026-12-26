package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

// quotaEventAdapter 为具体仓储增加事件消费能力，其他操作由通用适配器处理。
type quotaEventAdapter struct {
	userPlatformQuotaServiceAdapter
	events *userPlatformQuotaRepository
}

// NewUserPlatformQuotaServiceAdapter 将 UserPlatformQuotaRepository 实现包装为
// 满足 service.UserPlatformQuotaRepository 接口的适配器。
func NewUserPlatformQuotaServiceAdapter(repo UserPlatformQuotaRepository) service.UserPlatformQuotaRepository {
	adapter := userPlatformQuotaServiceAdapter{inner: repo}
	if impl, ok := repo.(*userPlatformQuotaRepository); ok {
		return &quotaEventAdapter{userPlatformQuotaServiceAdapter: adapter, events: impl}
	}
	return &adapter
}

// userPlatformQuotaServiceAdapter 通过统一接口适配仓储操作。
type userPlatformQuotaServiceAdapter struct {
	inner UserPlatformQuotaRepository
}

func (a *userPlatformQuotaServiceAdapter) GetByUserPlatform(ctx context.Context, userID int64, platform string) (*service.UserPlatformQuotaRecord, error) {
	rec, err := a.inner.GetByUserPlatform(ctx, userID, platform)
	if err != nil || rec == nil {
		return nil, err
	}
	record := service.UserPlatformQuotaRecord(*rec)
	return &record, nil
}

// IncrementUsageWithReset 原子累加 cost。
func (a *userPlatformQuotaServiceAdapter) IncrementUsageWithReset(ctx context.Context, userID int64, platform string, cost float64, now time.Time) error {
	return a.inner.IncrementUsageWithReset(ctx, userID, platform, cost, now)
}

// ListByUser 查询用户的所有平台配额记录。
func (a *userPlatformQuotaServiceAdapter) ListByUser(ctx context.Context, userID int64) ([]service.UserPlatformQuotaRecord, error) {
	rows, err := a.inner.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]service.UserPlatformQuotaRecord, len(rows))
	for i, r := range rows {
		out[i] = service.UserPlatformQuotaRecord(r)
	}
	return out, nil
}

// BulkInsertInitial 只导入限额，忽略已有用量及其窗口。
func (a *userPlatformQuotaServiceAdapter) BulkInsertInitial(ctx context.Context, records []service.UserPlatformQuotaRecord) error {
	repoRecords := make([]UserPlatformQuotaRecord, len(records))
	for i, r := range records {
		repoRecords[i] = UserPlatformQuotaRecord{
			UserID:          r.UserID,
			Platform:        r.Platform,
			DailyLimitUSD:   r.DailyLimitUSD,
			WeeklyLimitUSD:  r.WeeklyLimitUSD,
			MonthlyLimitUSD: r.MonthlyLimitUSD,
		}
	}
	return a.inner.BulkInsertInitial(ctx, repoRecords)
}

// UpsertForUser 全量替换。
func (a *userPlatformQuotaServiceAdapter) UpsertForUser(ctx context.Context, userID int64, records []service.UserPlatformQuotaRecord) error {
	repoRecords := make([]UserPlatformQuotaRecord, len(records))
	for i, r := range records {
		repoRecords[i] = UserPlatformQuotaRecord(r)
	}
	return a.inner.UpsertForUser(ctx, userID, repoRecords)
}

// ResetExpiredWindow 转发至 repository.ResetExpiredWindow，并包装 sentinel。
func (a *userPlatformQuotaServiceAdapter) ResetExpiredWindow(ctx context.Context, userID int64, platform string, window string, newStart time.Time) error {
	err := a.inner.ResetExpiredWindow(ctx, userID, platform, window, newStart)
	if errors.Is(err, ErrUserPlatformQuotaNotFound) {
		return fmt.Errorf("%w: %w", service.ErrUserPlatformQuotaNotFound, err)
	}
	return err
}

// BatchSnapshotUsage 转换 []service.UserPlatformQuotaSnapshot → []UserPlatformQuotaSnapshot，
// 并将 repository FK sentinel 包装为 service sentinel。
func (a *userPlatformQuotaServiceAdapter) BatchSnapshotUsage(ctx context.Context, snapshots []service.UserPlatformQuotaSnapshot, now time.Time) error {
	repoSnaps := make([]UserPlatformQuotaSnapshot, len(snapshots))
	for i, s := range snapshots {
		repoSnaps[i] = UserPlatformQuotaSnapshot(s)
	}
	err := a.inner.BatchSnapshotUsage(ctx, repoSnaps, now)
	if errors.Is(err, ErrUserPlatformQuotaFKViolation) {
		return fmt.Errorf("%w: %v", service.ErrUserPlatformQuotaFKViolation, err)
	}
	return err
}

// ConsumeQuotaEvents exposes the durable consumer through a narrow optional port.
func (a *quotaEventAdapter) ConsumeQuotaEvents(ctx context.Context, limit int, invalidate func(context.Context, int64, string) error) (int, error) {
	return a.events.ConsumeQuotaEvents(ctx, limit, invalidate)
}

package service

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ctxkey"
	"github.com/tidwall/gjson"
)

// A bare HTTP denial can come from a relay or edge; require credential evidence.
func isCommandCodeInvalidCredential(status int, body []byte) bool {
	if (status != http.StatusUnauthorized && status != http.StatusForbidden) || !gjson.ValidBytes(body) {
		return false
	}
	if commandCodePlanError(status, body) != "" {
		return false
	}
	// 官方错误契约（2026-09-21）：401 的信封类型即 authentication_error，
	// 表示鉴权缺失或无效。类型本身就是凭据证据，不依赖 message 文案。
	if status == http.StatusUnauthorized && commandCodeUpstreamErrorType(body) == "authentication_error" {
		return true
	}
	code := strings.ToUpper(strings.TrimSpace(gjson.GetBytes(body, "error.code").String()))
	switch code {
	case "INVALID_API_KEY", "INVALID_KEY", "API_KEY_REVOKED", "KEY_REVOKED":
		return true
	}
	message := strings.ToLower(gjson.GetBytes(body, "error.message").String())
	return strings.Contains(message, "invalid api key") || strings.Contains(message, "invalid key") || strings.Contains(message, "api key has been revoked")
}

// This runs after pool/custom-code gates and explicit temporary rules.
func (s *RateLimitService) handleCommandCodeError(ctx context.Context, account *Account, status int, body []byte, requestedModel ...string) (handled, disable bool) {
	if isCommandCodeInvalidCredential(status, body) {
		message := "Command Code authentication failed"
		if !ctxkey.PrivateGatewayContent(ctx) {
			message += ": " + extractUpstreamErrorMessage(body)
		}
		s.handleAuthError(ctx, account, message)
		return true, true
	}
	switch status {
	case http.StatusPaymentRequired:
		until := time.Now().Add(20 * time.Minute)
		if err := s.accountRepo.SetTempUnschedulable(ctx, account.ID, until, "commandcode_payment_required: payment or balance must recover"); err != nil {
			slog.Warn("commandcode_payment_cooldown_failed", "account_id", account.ID, "error", err)
			return true, false
		}
		s.notifyAccountSchedulingBlocked(account, until, "commandcode_payment_required")
		return true, true
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusBadRequest:
		// Plan/model restrictions do not disable the account globally, but
		// recording a model-scoped cooldown prevents immediately re-selecting
		// the same lower-plan account for that model.
		if status == http.StatusForbidden && commandCodePlanError(status, body) != "" {
			if model := strings.TrimSpace(firstRequestedModel(requestedModel)); model != "" && s.accountRepo != nil {
				until := time.Now().Add(30 * time.Minute)
				if err := s.accountRepo.SetModelRateLimit(ctx, account.ID, model, until, "commandcode_model_not_in_plan"); err != nil {
					slog.Warn("commandcode_plan_model_cooldown_failed", "account_id", account.ID, "model", model, "error", err)
				}
			}
		}
		return true, false
	case http.StatusTooManyRequests:
		winner := pickLatestResetSchedulingCandidate(commandCodeUsageWindows(account, time.Now()), 100, time.Now())
		if winner == nil {
			s.apply429FallbackRateLimit(ctx, account, "commandcode_usage_window_unknown")
			return true, false
		}
		if err := s.accountRepo.SetRateLimited(ctx, account.ID, *winner.until); err != nil {
			slog.Warn("commandcode_rate_limit_failed", "account_id", account.ID, "error", err)
			return true, false
		}
		s.notifyAccountSchedulingBlocked(account, *winner.until, "429")
		return true, false
	}
	return false, false
}

// Only observed, supported windows with finite usage and a future reset may
// affect scheduling. Failed probes invalidate support without inventing usage.
func commandCodeUsageWindows(account *Account, now time.Time) []*accountSchedulingThresholdCandidate {
	if !account.IsCommandCode() || account.Extra["commandcode_usage_supported"] != true {
		return nil
	}
	var windows []*accountSchedulingThresholdCandidate
	for _, window := range []string{"5h", "weekly"} {
		used, valid := cnParseF64(account.Extra["commandcode_"+window+"_used_percent"])
		reset := parseSchedulingResetAt(account.Extra["commandcode_"+window+"_reset_at"])
		if !valid || math.IsNaN(used) || math.IsInf(used, 0) || used < 0 || reset == nil || !reset.After(now) {
			continue
		}
		windows = append(windows, &accountSchedulingThresholdCandidate{window: window, scope: PlatformCommandCode, usedPercent: used, until: reset})
	}
	return windows
}

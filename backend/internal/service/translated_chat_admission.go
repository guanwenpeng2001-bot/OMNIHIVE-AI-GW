package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// An inbound cache marker is a reservation hint, not measured usage. Only a
// protocol translator whose outbound wire dropped Anthropic cache_control
// directives (Messages-to-Chat, Messages-to-Responses without cache markers,
// or Cursor/Gemini/Antigravity native transports) may clear the cache-creation
// hint. A different account or retry starts with the original conservative
// estimate.
type translatedChatKey struct{}

// strippedCacheControlKey marks an attempt whose outbound Anthropic /v1/messages
// body had its cache_control directives removed because the resolved tariff does
// not price cache writes.
type strippedCacheControlKey struct{}

func translatedChatEstimate(ctx context.Context, accountID int64, estimate RequestBudgetEstimate) RequestBudgetEstimate {
	if estimate.CacheCreationTokens <= 0 || accountID <= 0 {
		return estimate
	}
	if native, ok := ctx.Value(nativeLaneKey{}).(nativeLaneModel); ok && native.accountID == accountID &&
		(native.platform == PlatformCursor || native.platform == PlatformGemini || native.platform == PlatformAntigravity) {
		estimate.CacheCreationTokens = 0
		return estimate
	}
	wire, ok := ctx.Value(tpmWireKey{}).(tpmWireRequest)
	if !ok || len(wire.body) == 0 || !json.Valid(wire.body) || wireBodyHasCacheControl(wire.body) {
		return estimate
	}
	if strippedOwner, _ := ctx.Value(strippedCacheControlKey{}).(int64); strippedOwner == accountID {
		estimate.CacheCreationTokens = 0
		return estimate
	}
	owner, _ := ctx.Value(translatedChatKey{}).(int64)
	validPath := strings.HasSuffix(wire.path, "/chat/completions") || strings.HasSuffix(wire.path, "/responses")
	if owner != accountID || !validPath {
		return estimate
	}
	// Keep every input token at the full input rate. Actual cache units,
	// including unpriced ones, continue through normal receipt settlement.
	estimate.CacheCreationTokens = 0
	return estimate
}

// wireBodyHasCacheControl inspects actual JSON protocol fields rather than raw
// byte substrings so literal mentions of "cache_control" inside prompt text do
// not block admission estimate clearing.
func wireBodyHasCacheControl(body []byte) bool {
	if !bytes.Contains(body, []byte("cache_control")) && !bytes.Contains(body, []byte("prompt_cache_breakpoint")) {
		return false
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return false
	}
	hasActive := func(v gjson.Result) bool {
		return v.Exists() && v.Type != gjson.Null && v.Type != gjson.False
	}
	if hasActive(root.Get("cache_control")) || hasActive(root.Get("prompt_cache_breakpoint")) {
		return true
	}
	for _, listKey := range []string{"system", "tools"} {
		found := false
		root.Get(listKey).ForEach(func(_, item gjson.Result) bool {
			if item.IsObject() && hasActive(item.Get("cache_control")) {
				found = true
				return false
			}
			return true
		})
		if found {
			return true
		}
	}
	for _, listKey := range []string{"messages", "input"} {
		found := false
		root.Get(listKey).ForEach(func(_, item gjson.Result) bool {
			if !item.IsObject() {
				return true
			}
			if hasActive(item.Get("cache_control")) || hasActive(item.Get("prompt_cache_breakpoint")) {
				found = true
				return false
			}
			if content := item.Get("content"); content.IsArray() {
				content.ForEach(func(_, part gjson.Result) bool {
					if part.IsObject() && (hasActive(part.Get("cache_control")) || hasActive(part.Get("prompt_cache_breakpoint"))) {
						found = true
						return false
					}
					return true
				})
			}
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// clearAnthropicToolCacheControl drops tool-level cache_control breakpoints
// before an Anthropic Messages request is lowered to Chat Completions or
// Cursor, which cannot represent that directive. Message/system cache_control
// handling is left to each upstream's own capability path.
func clearAnthropicToolCacheControl(req *apicompat.AnthropicRequest) {
	if req == nil {
		return
	}
	for i := range req.Tools {
		req.Tools[i].CacheControl = nil
	}
}

// stripAnthropicCacheControl removes Anthropic cache_control keys from the root,
// system, tools, and messages/content blocks while leaving all other fields intact.
func stripAnthropicCacheControl(body []byte) ([]byte, bool) {
	if !wireBodyHasCacheControl(body) {
		return body, false
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return body, false
	}
	var paths []string
	if root.Get("cache_control").Exists() {
		paths = append(paths, "cache_control")
	}
	for _, listKey := range []string{"system", "tools"} {
		idx := 0
		root.Get(listKey).ForEach(func(_, item gjson.Result) bool {
			if item.IsObject() && item.Get("cache_control").Exists() {
				paths = append(paths, fmt.Sprintf("%s.%d.cache_control", listKey, idx))
			}
			idx++
			return true
		})
	}
	msgIdx := 0
	root.Get("messages").ForEach(func(_, item gjson.Result) bool {
		if item.IsObject() {
			if item.Get("cache_control").Exists() {
				paths = append(paths, fmt.Sprintf("messages.%d.cache_control", msgIdx))
			}
			if content := item.Get("content"); content.IsArray() {
				partIdx := 0
				content.ForEach(func(_, part gjson.Result) bool {
					if part.IsObject() && part.Get("cache_control").Exists() {
						paths = append(paths, fmt.Sprintf("messages.%d.content.%d.cache_control", msgIdx, partIdx))
					}
					partIdx++
					return true
				})
			}
		}
		msgIdx++
		return true
	})
	if len(paths) == 0 {
		return body, false
	}
	updated := body
	changed := false
	for _, path := range paths {
		if next, err := sjson.DeleteBytes(updated, path); err == nil {
			updated = next
			changed = true
		}
	}
	return updated, changed
}

// compositeTargetDropsCacheControl reports whether a composite fallback target
// unconditionally drops Anthropic cache_control directives for the given inbound
// protocol.
func compositeTargetDropsCacheControl(protocol string, target CompositeRouteTarget) bool {
	if protocol != "anthropic" {
		return false
	}
	switch target.TargetPlatform {
	case PlatformGemini, PlatformWorkBuddy, PlatformMistral, PlatformHunyuan, PlatformGrok, PlatformKilo:
		return true
	case PlatformAntigravity:
		return target.AccountType != AccountTypeUpstream
	default:
		return false
	}
}

func requestPlanGroup(ctx context.Context) *Group {
	plan := GatewayRequestPlanFromContext(ctx)
	if plan == nil {
		return nil
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	if plan.budgetEstimate != nil {
		return plan.budgetEstimate.Group
	}
	return nil
}

// shouldStripUnpricedCacheControl reports whether the resolved token tariff for
// (platform, model) prices regular input/output tokens while leaving cache_write
// unpriced. Only in that case should outbound cache_control be stripped so the
// request runs safely at input/output rates without creating an unpriced receipt.
func shouldStripUnpricedCacheControl(ctx context.Context, billing *BillingService, channels *ChannelService, platform, model string, group *Group) bool {
	if billing == nil || strings.TrimSpace(model) == "" {
		return false
	}
	if group == nil {
		group = requestPlanGroup(ctx)
	}
	targetCtx := WithResolvedTargetPlatform(ctx, platform)
	resolver := NewModelPricingResolver(channels, billing)
	resolved := resolver.Resolve(targetCtx, PricingInput{
		Model:    model,
		Provider: platform,
		Group:    group,
		GroupID:  pricingGroupID(&APIKey{Group: group}),
	})
	if resolved == nil || resolved.pricingErr != nil || resolved.Mode != BillingModeToken {
		return false
	}
	// Verify regular input/output pricing exists first; truly unpriced models
	// must continue failing admission with ErrModelPricingUnavailable.
	if _, err := billing.CalculateCostUnified(CostInput{
		Ctx: targetCtx, Model: model, Provider: platform, Group: group, GroupID: pricingGroupID(&APIKey{Group: group}),
		Resolver: resolver, Resolved: resolved, RateMultiplier: 1,
		Tokens: UsageTokens{InputTokens: 1, OutputTokens: 1}, RequestCount: 1,
	}); err != nil {
		return false
	}
	_, err := billing.CalculateCostUnified(CostInput{
		Ctx: targetCtx, Model: model, Provider: platform, Group: group, GroupID: pricingGroupID(&APIKey{Group: group}),
		Resolver: resolver, Resolved: resolved, RateMultiplier: 1,
		Tokens: UsageTokens{CacheCreationTokens: 1}, RequestCount: 1,
	})
	return errors.Is(err, ErrModelPricingUnavailable)
}

// resolveAutoCacheWritePricing checks whether the resolved tariff for (platform, model)
// prices 5m cache writes and explicit 1h cache writes. When billing is nil (unit tests
// without billing wired), returns (true, true) to preserve standalone unit behavior.
func resolveAutoCacheWritePricing(ctx context.Context, billing *BillingService, channels *ChannelService, platform, model string, group *Group) (has5m, hasExplicit1h bool) {
	if billing == nil {
		return true, true
	}
	if strings.TrimSpace(model) == "" {
		return false, false
	}
	if group == nil {
		group = requestPlanGroup(ctx)
	}
	targetCtx := WithResolvedTargetPlatform(ctx, platform)
	resolver := NewModelPricingResolver(channels, billing)
	resolved := resolver.Resolve(targetCtx, PricingInput{
		Model:    model,
		Provider: platform,
		Group:    group,
		GroupID:  pricingGroupID(&APIKey{Group: group}),
	})
	if resolved == nil || resolved.pricingErr != nil || resolved.Mode != BillingModeToken {
		return false, false
	}
	_, err5m := billing.CalculateCostUnified(CostInput{
		Ctx: targetCtx, Model: model, Provider: platform, Group: group, GroupID: pricingGroupID(&APIKey{Group: group}),
		Resolver: resolver, Resolved: resolved, RateMultiplier: 1,
		Tokens: UsageTokens{CacheCreationTokens: 1, CacheCreation5mTokens: 1}, RequestCount: 1,
	})
	has5m = err5m == nil
	if !has5m {
		return false, false
	}
	// Check whether an explicit 1h cache-write tariff exists (not just a single-price 5m fallback).
	if resolved.channelPricing != nil {
		if resolved.channelPricing.CacheWrite1hPrice != nil {
			hasExplicit1h = true
		} else {
			for _, iv := range resolved.channelPricing.Intervals {
				if iv.CacheWrite1hPrice != nil {
					hasExplicit1h = true
					break
				}
			}
		}
	} else if len(resolved.Intervals) > 0 {
		for _, iv := range resolved.Intervals {
			if iv.CacheWrite1hPrice != nil {
				hasExplicit1h = true
				break
			}
		}
	} else if resolved.BasePricing != nil {
		hasExplicit1h = resolved.BasePricing.hasTokenPrice("cache_write_1h", resolved.BasePricing.CacheCreation1hPrice)
	}
	return has5m, hasExplicit1h
}

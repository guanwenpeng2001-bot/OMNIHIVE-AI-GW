package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/identity"
)

// ReadRunSubscription bypasses the gateway cache for selected-key checks.
func (s *SubscriptionService) ReadRunSubscription(ctx context.Context, userID, groupID int64) (*UserSubscription, error) {
	if s == nil || s.userSubRepo == nil {
		return nil, errors.New("subscription repository unavailable")
	}
	sub, err := s.userSubRepo.GetActiveByUserIDAndGroupID(ctx, userID, groupID)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, ErrSubscriptionNotFound
	}
	copy := *sub
	return &copy, nil
}

func ModelAccessFromContext(ctx context.Context) (ModelAccessSnapshot, bool) {
	if ctx == nil {
		return ModelAccessSnapshot{}, false
	}
	snapshot, ok := ctx.Value(modelAccessSnapshotKey{}).(ModelAccessSnapshot)
	return snapshot, ok
}

func (s ModelAccessSnapshot) keyModels() identity.EffectiveKeyModels {
	if s.KeyRestriction != nil {
		return *s.KeyRestriction
	}
	return identity.EffectiveKeyModels{Rule: s.Key, Exclude: s.KeyExclude}
}

func (s ModelAccessSnapshot) excludesKeyModel(match func(string) bool) bool {
	return slices.ContainsFunc(s.KeyExclude, match) ||
		(s.KeyRestriction != nil && slices.ContainsFunc(s.KeyRestriction.Exclude, match))
}

// Match native exclusions with the same case comparison as a matched route
// alias. Stable IDs still compare exactly, including the declared alias's ID.
func (s ModelAccessSnapshot) excludesCompositeAlias(model string, declaredAliases []string) bool {
	if len(s.KeyExclude) == 0 && len(s.keyModels().Exclude) == 0 {
		return false
	}
	var declaredID string
	if s.ProjectKeyPlatform != "" {
		for _, alias := range declaredAliases {
			if alias != model && strings.EqualFold(alias, model) {
				declaredID = catalog.StableID(s.ProjectKeyPlatform, alias)
				break
			}
		}
	}
	match := identity.NativeModelMatch(s.ProjectKeyPlatform, model)
	return s.excludesKeyModel(func(entry string) bool {
		return match(entry) || (declaredID != "" && entry == declaredID) ||
			(!identity.IsStableModelID(entry) && strings.EqualFold(entry, model))
	})
}

func (s ModelAccessSnapshot) excludesRequestedCompositeAlias(ctx context.Context, model string) bool {
	request, ok := aliasRequestFromContext(ctx)
	return ok && request.requested != request.canonical &&
		(model == request.requested || model == request.canonical) &&
		s.excludesCompositeAlias(request.requested, nil)
}

func (s ModelAccessSnapshot) AllowsKeyModel(model string, matches, excludes func(string) bool) bool {
	return model != "" && s.KeyGroup.Allows(model) && s.keyModels().AllowsWithExclusions(matches, excludes)
}

// AllowsDispatchModel checks the refreshed key policy, including exclusions
// on the selected wire name and the declared spelling of a composite alias.
func (s ModelAccessSnapshot) AllowsDispatchModel(ctx context.Context, model string) bool {
	match := identity.NativeModelMatch(s.ProjectKeyPlatform, model)
	if !s.AllowsKeyModel(model, match, match) {
		return false
	}
	plan := GatewayRequestPlanFromContext(ctx)
	if plan == nil || plan.compositeAccess.public == "" || (len(s.KeyExclude) == 0 && len(s.keyModels().Exclude) == 0) {
		return true
	}
	names := plan.compositeAccess
	if names.alias != "" && s.excludesCompositeAlias(names.alias, names.declaredAliases) {
		return false
	}
	selected, ok := ResolvedUpstreamModelFromContext(ctx)
	if !ok {
		selected = names.upstream
	}
	if selected != "" && s.excludesKeyModel(identity.NativeModelMatch(s.ProjectKeyPlatform, selected)) {
		return false
	}
	// Account and channel mappings can change the serialized model again.
	native, _ := ctx.Value(nativeLaneKey{}).(nativeLaneModel)
	final := native.model
	if final == "" {
		wire, _ := ctx.Value(tpmWireKey{}).(tpmWireRequest)
		final = strings.TrimSpace(wire.modelName())
	}
	return final == "" || final == selected || !s.excludesKeyModel(identity.NativeModelMatch(s.ProjectKeyPlatform, final))
}

func (s ModelAccessSnapshot) DeniesAllKeyModels() bool {
	return s.keyModels().DeniesAll()
}

func (s ModelAccessSnapshot) AllowsCatalogAccountModel(id int64, matches, excludes func(string) bool) bool {
	rule, ok := s.AccountRestrictions[id]
	if !ok {
		rule = identity.EffectiveKeyModels{Rule: s.Accounts[id], Exclude: s.AccountExcludes[id]}
	}
	return rule.AllowsWithExclusions(matches, excludes)
}

// visibleKeyModels adapts the decision to the legacy finite-list resolver.
// Native entries can prove a match against a stable ID in another list.
func (s ModelAccessSnapshot) visibleKeyModels() []string {
	if s.KeyRestriction == nil {
		return s.Key
	}
	p := s.keyModels()
	if p.Ceiling == nil && p.Rule == nil && p.Named == nil {
		return nil
	}
	out := []string{}
	added := map[string]bool{}
	for _, entries := range [][]string{p.Ceiling, p.Rule, p.Named} {
		for _, entry := range entries {
			if !p.Allows(identity.NativeModelMatch(s.ProjectKeyPlatform, entry)) {
				continue
			}
			if s.RestrictedKey && s.ProjectKeyPlatform != "" && !identity.IsStableModelID(entry) {
				entry = catalog.StableID(s.ProjectKeyPlatform, entry)
			}
			if !added[entry] {
				added[entry] = true
				out = append(out, entry)
			}
		}
	}
	return out
}

// WithIssuedKeyPolicy supports adapters that already hold an authenticated
// credential policy. The current database snapshot takes precedence.
func WithIssuedKeyPolicy(ctx context.Context, issued *identity.KeyPolicy) context.Context {
	if issued == nil {
		return ctx
	}
	snapshot, _ := ModelAccessFromContext(ctx)
	if snapshot.RestrictedKey {
		return ctx
	}
	policy := snapshot.keyModels()
	policy.Ceiling = identity.IssuedModelCeiling(issued.Mode, issued.Models)
	snapshot.ProjectKeyPlatform = issued.Platform
	snapshot.RestrictedKey = true
	snapshot.KeyRestriction = &policy
	return withModelAccessSnapshot(ctx, snapshot)
}

func AllowsAuthenticatedKeyModels(ctx context.Context, issued *identity.KeyPolicy, action string, models []string) bool {
	if _, ok := ModelAccessFromContext(ctx); !ok {
		return identity.AllowsIssuedKeyModel(issued, action, models)
	}
	if issued == nil || !slices.Contains(issued.Actions, action) {
		return false
	}
	if identity.KeyMetadataAction(action) {
		return true
	}
	snapshot, _ := ModelAccessFromContext(WithIssuedKeyPolicy(ctx, issued))
	if len(models) == 0 {
		return !snapshot.keyModels().Restricted()
	}
	for _, model := range models {
		match := identity.NativeModelMatch(snapshot.ProjectKeyPlatform, model)
		if !snapshot.AllowsKeyModel(model, match, match) || snapshot.excludesRequestedCompositeAlias(ctx, model) {
			return false
		}
	}
	return true
}

func AuthenticatedKeyNeedsModel(ctx context.Context) bool {
	snapshot, _ := ModelAccessFromContext(ctx)
	return snapshot.keyModels().Restricted()
}

func AuthenticatedKeyDeniesAll(ctx context.Context) bool {
	snapshot, _ := ModelAccessFromContext(ctx)
	return snapshot.DeniesAllKeyModels()
}

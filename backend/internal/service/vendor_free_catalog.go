package service

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// A public price suffix alone cannot enable a model on a free account.
func verifiedFreeCatalogModel(a *Account, id string) bool {
	if a == nil || shouldSkipAccountRelayModel(id) || strings.HasPrefix(id, "stealth/") {
		return false
	}
	switch {
	case a.IsOpenRouterFreeModel(id):
		return verifiedOpenRouterFreeTariff(a, id)
	case a.IsKiloFree():
		return verifiedKiloFreeTariff(a, id)
	case a.IsOpenCodeZenFree():
		return zenFreeModelAllowed(a, id)
	}
	return false
}

func verifiedFreeCatalogModels(a *Account) []string {
	snapshot := a.GetUpstreamModelCatalog()
	if snapshot == nil || !snapshot.Complete || snapshot.SourceKind != "live" || !modelCatalogIdentityMatches(a, nil, snapshot) || a.ModelCatalogState().Result != "succeeded" {
		return nil
	}
	var ids []string
	for _, member := range snapshot.EligibleModels {
		if len(member.Endpoints) == 0 || !slices.Contains(snapshot.DiscoveredModels, member.ID) {
			continue
		}
		if a.Platform == PlatformOpenRouter && !a.IsOpenRouterFreeModel(member.ID) {
			continue
		}
		metadata, ok := a.GetUpstreamModelMetadata(member.ID)
		if ok && metadata.Free != nil && *metadata.Free && verifiedFreeCatalogModel(a, member.ID) {
			ids = append(ids, member.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Preview and apply use identical scopes. The unified selection writer locks
// each affected account inside the vendor sync transaction. An administrator's
// subsequent manual selection ends automatic tracking.
func (s *VendorCatalogSyncService) syncFreeSelections(ctx context.Context, accounts []Account, res *VendorCatalogSyncResult) error {
	for i := range accounts {
		a := &accounts[i]
		if a.IsShadow() || a.Status != StatusActive || (a.Platform != PlatformOpenRouter && !a.IsKiloFree() && !a.IsOpenCodeZenFree()) {
			continue
		}
		view := AccountModelSelectionView(a)
		state := a.ModelCatalogState()
		if !view.Scope.FollowFreeCatalog || view.Mode != ModelSelectionRestricted || view.Scope.IdentityRevision != state.IdentityRevision || len(view.ModelMapping) != 0 {
			continue
		}
		ids := verifiedFreeCatalogModels(a)
		if len(ids) == 0 || slices.Equal(ids, view.Models) {
			continue
		}
		cmd := ModelSelectionCommand{Mode: ModelSelectionRestricted, FollowFreeCatalog: true,
			ExpectedIdentityRevision: &state.IdentityRevision, ExpectedRulesRevision: &state.RulesRevision,
			ActorID: view.Scope.ConfirmedBy, Source: ModelSelectionAccountWrite, Reason: view.Scope.Reason}
		var result ModelSelectionResult
		var err error
		if res.DryRun {
			result, err = ResolveLockedModelSelection(a, cmd)
		} else {
			repo, _ := s.accountRepo.(ModelSelectionRepository)
			result, err = NewAccountModelSelectionService(repo).SaveModelSelection(ctx, a.ID, cmd)
		}
		if err != nil {
			return err
		}
		state.RulesRevision = result.RulesRevision
		a.Extra = maps.Clone(a.Extra)
		a.Extra[UpstreamModelAllowlistExtraKey] = result.Scope
		a.Extra[UpstreamModelCatalogStateExtraKey] = state
		a.modelCatalogReadEvidence = nil
		res.FreeSelectionsUpdated++
	}
	return nil
}

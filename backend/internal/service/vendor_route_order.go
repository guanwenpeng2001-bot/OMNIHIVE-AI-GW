package service

import "slices"

// Reconcile membership independently from the operator's execution policy.
// Match by provider and exact wire name, not provider alone: one account may
// expose multiple paid, free or regional names for the same public model.
func preserveVendorTargetOrder(current CompositeModelRoute, desired CompositeRouteInput) CompositeRouteInput {
	if len(current.Targets) == 0 || len(desired.Targets) == 0 || !managedVendorRoute(current.Notes) {
		return desired
	}
	remaining := slices.Clone(desired.Targets)
	targets := make([]CompositeRouteTarget, 0, len(remaining))
	for _, saved := range current.Targets {
		i := slices.IndexFunc(remaining, func(candidate CompositeRouteTarget) bool {
			return candidate.TargetPlatform == saved.TargetPlatform && candidate.UpstreamModel == saved.UpstreamModel
		})
		if i < 0 {
			continue
		}
		// A new hosted-account restriction must not be weakened by old data.
		if required := remaining[i].AccountType; required != "" {
			saved.AccountType = required
		}
		targets = append(targets, saved)
		remaining = slices.Delete(remaining, i, i+1)
	}
	if len(targets) == 0 {
		return desired
	}
	// Keep a deliberately demoted default provider at the end, even when a
	// subsequent discovery adds an exit. Other newcomers follow saved choices.
	insert := len(targets)
	last := targets[insert-1].TargetPlatform
	if len(targets) == 1 && len(desired.Targets) > 1 && last == desired.Targets[len(desired.Targets)-1].TargetPlatform && last != desired.Targets[0].TargetPlatform {
		insert = 0
	}
	if targets[0].TargetPlatform != last && (last == desired.Targets[0].TargetPlatform || last == desired.Targets[len(desired.Targets)-1].TargetPlatform) {
		for insert > 0 && targets[insert-1].TargetPlatform == last {
			insert--
		}
	}
	targets = slices.Insert(targets, insert, remaining...)
	if !slices.ContainsFunc(targets, func(t CompositeRouteTarget) bool { return t.Enabled }) {
		// The only enabled target disappeared. Do not silently re-enable any
		// disabled exit or synthesize a new primary from it.
		desired.Enabled = false
		targets = slices.Clone(current.Targets)
	}
	for i := range targets {
		targets[i].Position = i
	}
	desired.Targets = targets
	for _, t := range targets {
		if t.Enabled {
			desired.TargetPlatform, desired.UpstreamModel, desired.AccountType = t.TargetPlatform, t.UpstreamModel, t.AccountType
			break
		}
	}
	desired.Priority = current.Priority
	return desired
}

// Set the default order for new routes. The reconciliation step respects the
// saved order for existing targets. Each provider keeps its wire-name ordering.
func relayFirstRoute(r CompositeRouteInput, native string) CompositeRouteInput {
	if native == "" || len(r.Targets) < 2 {
		return r
	}
	r.Targets = slices.Clone(r.Targets)
	slices.SortStableFunc(r.Targets, func(a, b CompositeRouteTarget) int {
		if (a.TargetPlatform == native) == (b.TargetPlatform == native) {
			return 0
		}
		if a.TargetPlatform == native {
			return 1
		}
		return -1
	})
	for i := range r.Targets {
		r.Targets[i].Position = i
	}
	for _, t := range r.Targets {
		if t.Enabled {
			r.TargetPlatform, r.AccountType, r.UpstreamModel = t.TargetPlatform, t.AccountType, t.UpstreamModel
			break
		}
	}
	return r
}

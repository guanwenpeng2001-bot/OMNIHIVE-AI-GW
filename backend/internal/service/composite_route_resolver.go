package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const compositeRouteModelUnavailable = "model is not available for this key"

type CompositeRouteResolver struct {
	repo                   CompositeModelRouteRepository
	modelOwnershipResolver CompositeModelOwnershipResolver
}

// Keep the dependency cause available to errors.Is without requiring dispatch
// diagnostics to log database/transport error text (which may contain secrets).
type compositeRouteResolutionError struct {
	stage string
	cause error
}

func (err *compositeRouteResolutionError) Error() string {
	if err.stage == "list_routes" {
		return fmt.Sprintf("list composite routes: %v", err.cause)
	}
	return fmt.Sprintf("resolve account model ownership: %v", err.cause)
}

func (err *compositeRouteResolutionError) Unwrap() error { return err.cause }

func NewCompositeRouteResolver(repo CompositeModelRouteRepository) *CompositeRouteResolver {
	return &CompositeRouteResolver{repo: repo}
}

func (r *CompositeRouteResolver) SetModelOwnershipResolver(resolver CompositeModelOwnershipResolver) {
	if r != nil {
		r.modelOwnershipResolver = resolver
	}
}

func (r *CompositeRouteResolver) Resolve(ctx context.Context, groupID int64, model, endpoint string) (CompositeRouteDecision, error) {
	model = strings.TrimSpace(model)
	endpoint = normalizeCompositeRouteEndpoint(endpoint)
	decision := CompositeRouteDecision{
		GroupID:     groupID,
		PublicModel: model,
		Endpoint:    endpoint,
	}
	if model == "" {
		decision.Reason = "model is required"
		return decision, nil
	}

	if r != nil && r.repo != nil && groupID > 0 {
		routes, err := r.repo.ListByGroup(ctx, groupID, false)
		if err != nil {
			return decision, &compositeRouteResolutionError{stage: "list_routes", cause: err}
		}
		var route CompositeModelRoute
		var matched bool
		if index, ok := r.repo.(gatewayCatalogRoutes); ok && index.byName != nil {
			route, matched = index.match(model, endpoint)
		} else {
			route, matched = matchCompositeRoute(routes, model, endpoint)
		}
		if matched {
			publicModel := model
			var requestedAlias string
			if route.MatchType == CompositeRouteMatchExact && len(route.Aliases) > 0 {
				publicModel = strings.TrimSpace(route.PublicModel)
				if publicModel != model {
					requestedAlias = model
				}
				snapshot, _ := ModelAccessFromContext(ctx)
				if !visibleModelPolicyAllows(ctx, publicModel) || !visibleModelPolicyAllows(ctx, model) ||
					(requestedAlias != "" && snapshot.excludesCompositeAlias(requestedAlias, route.Aliases)) {
					decision.RequestedAlias = requestedAlias
					decision.Reason = compositeRouteModelUnavailable
					return decision, nil
				}
			}
			targets := route.EffectiveTargets()
			if len(targets) == 0 {
				decision.Reason = "composite route has no enabled target"
				return decision, nil
			}
			primary := targets[0]
			upstreamModel := strings.TrimSpace(primary.UpstreamModel)
			if upstreamModel == "" {
				upstreamModel = publicModel
			}
			return CompositeRouteDecision{
				Matched:        true,
				Source:         CompositeRouteSourceExplicit,
				GroupID:        groupID,
				PublicModel:    publicModel,
				RequestedAlias: requestedAlias,
				TargetPlatform: primary.TargetPlatform,
				AccountType:    primary.AccountType,
				UpstreamModel:  upstreamModel,
				Endpoint:       endpoint,
				Targets:        targets,
				Route:          &route,
			}, nil
		}
	}

	if qianwenSharedModelRequiresRoute(strings.TrimPrefix(strings.ToLower(model), "models/")) {
		decision.Reason = "shared model requires an explicit composite route"
		return decision, nil
	}

	if r != nil && r.modelOwnershipResolver != nil && groupID > 0 {
		ownership, err := r.modelOwnershipResolver(ctx, groupID, model)
		if err != nil {
			// A recognizable model can still use the existing detector when the
			// account catalog is temporarily unavailable. Unknown aliases cannot.
			if _, detectable := DetectModelPlatform(model); !detectable {
				return decision, &compositeRouteResolutionError{stage: "account_ownership", cause: err}
			}
		} else if ownership.Ambiguous {
			decision.Reason = "model is exposed by multiple provider platforms"
			return decision, nil
		} else if ownership.Matched {
			platform := strings.TrimSpace(ownership.TargetPlatform)
			if !isConcreteRequestPlatform(platform) {
				decision.Reason = "account model ownership has no concrete target platform"
				return decision, nil
			}
			return CompositeRouteDecision{
				Matched:        true,
				Source:         CompositeRouteSourceAccount,
				GroupID:        groupID,
				PublicModel:    model,
				TargetPlatform: platform,
				AccountType:    ownership.AccountType,
				UpstreamModel:  model,
				Endpoint:       endpoint,
				Targets:        singleCompositeRouteTarget(platform, ownership.AccountType, model),
			}, nil
		}
	}

	if platform, ok := DetectModelPlatform(model); ok {
		return CompositeRouteDecision{
			Matched:        true,
			Source:         CompositeRouteSourceDetector,
			GroupID:        groupID,
			PublicModel:    model,
			TargetPlatform: platform,
			UpstreamModel:  model,
			Endpoint:       endpoint,
			Targets:        singleCompositeRouteTarget(platform, "", model),
		}, nil
	}
	decision.Reason = "no explicit route or built-in detector match"
	return decision, nil
}

// singleCompositeRouteTarget builds the only target of a detector- or
// account-owned composite decision. Ordered fallback is configured on explicit
// routes only.
func singleCompositeRouteTarget(platform, accountType, upstreamModel string) []CompositeRouteTarget {
	return []CompositeRouteTarget{{
		Position:          0,
		TargetPlatform:    platform,
		AccountType:       accountType,
		UpstreamModel:     upstreamModel,
		LatencyPreference: CompositeTargetLatencyDefault,
		SchedulingWeight:  CompositeTargetDefaultWeight,
		Enabled:           true,
	}}
}

func matchCompositeRoute(routes []CompositeModelRoute, model, endpoint string) (CompositeModelRoute, bool) {
	if len(routes) == 0 {
		return CompositeModelRoute{}, false
	}

	type candidate struct {
		route          CompositeModelRoute
		matchStrength  int
		endpointWeight int
		prefixLen      int
	}
	var candidates []candidate
	for _, route := range routes {
		route.Endpoint = normalizeCompositeRouteEndpoint(route.Endpoint)
		if route.Endpoint != endpoint && route.Endpoint != CompositeRouteEndpointAny {
			continue
		}
		route.MatchType = normalizeCompositeRouteMatchType(route.MatchType)
		publicModel := strings.TrimSpace(route.PublicModel)
		if publicModel == "" {
			continue
		}

		matchStrength := 0
		prefixLen := len(publicModel)
		switch route.MatchType {
		case CompositeRouteMatchExact:
			switch {
			case publicModel == model:
				matchStrength = 3
			case compositeAliasMatches(route, model):
				matchStrength = 2
			default:
				continue
			}
		case CompositeRouteMatchPrefix:
			if !strings.HasPrefix(model, publicModel) {
				continue
			}
			matchStrength = 1
		default:
			continue
		}
		endpointWeight := 0
		if route.Endpoint == endpoint {
			endpointWeight = 1
		}
		candidates = append(candidates, candidate{
			route:          route,
			matchStrength:  matchStrength,
			endpointWeight: endpointWeight,
			prefixLen:      prefixLen,
		})
	}
	if len(candidates) == 0 {
		return CompositeModelRoute{}, false
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.matchStrength != b.matchStrength {
			return a.matchStrength > b.matchStrength
		}
		if a.endpointWeight != b.endpointWeight {
			return a.endpointWeight > b.endpointWeight
		}
		if a.prefixLen != b.prefixLen {
			return a.prefixLen > b.prefixLen
		}
		if a.route.Priority != b.route.Priority {
			return a.route.Priority < b.route.Priority
		}
		return a.route.ID < b.route.ID
	})
	return candidates[0].route, true
}

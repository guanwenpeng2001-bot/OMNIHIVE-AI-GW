package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/identity"
)

// VisibleModelSet is the finite, authorized public projection. Bindings are
// administration-only evidence: never serialize deployment IDs or credentials.
// FullyEnumerable=false means wildcard routing may accept additional concrete
// names; every such request must still authorize its public name and rebind.
type VisibleModelSet struct {
	Aliases         map[string]string `json:"-"`
	Models          []string
	Revision        string
	FullyEnumerable bool
	Bindings        map[string][]AccountModelBinding `json:"-"`
	// ExecutableEndpoints contains the complete, deduplicated endpoint union.
	ExecutableEndpoints map[string][]string `json:"-"`
}

// VisibleModelResolver is shared by gateway lists, plaza and channel views.
// Registry candidates and pricing are never membership evidence.
type VisibleModelResolver struct {
	gateway     *GatewayService
	detailModel string
}

type visibleModelPolicyKey struct{}
type visiblePolicyMemoKey struct{}

// This memo is owned by one synchronous projection attempt. A change of
// generation starts a new attempt with a fresh policy snapshot and memo.
func memoizedVisibleModelPolicy(ctx context.Context, model string, memo map[string]bool) bool {
	if allowed, found := memo[model]; found {
		return allowed
	}
	allowed := evaluateVisibleModelPolicy(ctx, model)
	memo[model] = allowed
	return allowed
}

// WithVisibleModelKeyPolicy freezes the authenticated Key policy for this
// request. nil inherits; a non-nil empty array denies all. Persistence/auth
// adapters must preserve that distinction when attaching the policy.
func WithVisibleModelKeyPolicy(ctx context.Context, models []string) context.Context {
	var policy []string
	if models != nil {
		policy = append([]string{}, models...)
	}
	return context.WithValue(ctx, visibleModelPolicyKey{}, policy)
}

func visibleModelPolicyAllows(ctx context.Context, model string) bool {
	if ctx == nil {
		return true
	}
	// Alias denials belong to the individual route decision. The projection
	// shares its memo for exact-name policy checks across all candidates.
	if _, routed := aliasRequestFromContext(ctx); routed {
		snapshot, _ := ModelAccessFromContext(ctx)
		if snapshot.excludesRequestedCompositeAlias(ctx, model) {
			return false
		}
	}
	if memo, ok := ctx.Value(visiblePolicyMemoKey{}).(map[string]bool); ok {
		return memoizedVisibleModelPolicy(ctx, model, memo)
	}
	return evaluateVisibleModelPolicy(ctx, model)
}

func evaluateVisibleModelPolicy(ctx context.Context, model string) bool {
	snapshot, _ := ctx.Value(modelAccessSnapshotKey{}).(ModelAccessSnapshot)
	if !snapshot.KeyGroup.Allows(model) {
		return false
	}
	// Project grants use exact native names or stable IDs. Applying the
	// group's case folding to a stable ID can admit an unrelated native name.
	if snapshot.RestrictedKey && !snapshot.keyModels().Allows(identity.NativeModelMatch(snapshot.ProjectKeyPlatform, model)) {
		return false
	}
	var catalogID string
	if snapshot.ProjectKeyPlatform != "" {
		catalogID = catalog.StableID(snapshot.ProjectKeyPlatform, model)
	}
	if snapshot.excludesKeyModel(func(excluded string) bool {
		return excluded == model || (catalogID != "" && excluded == catalogID)
	}) {
		return false
	}
	policy, _ := ctx.Value(visibleModelPolicyKey{}).([]string)
	if policy == nil {
		return true
	}
	if strings.TrimSpace(model) == "" {
		return false
	}
	if (GroupModelAllowlist{Enabled: true, Models: policy}).Allows(model) {
		return true
	}
	// Project keys may persist the scoped catalog ID in this rule, including
	// keys issued before default group selection was available.
	return catalogID != "" && slices.Contains(policy, catalogID)
}

var ErrVisibleModelRevisionChanged = errors.New("visible model catalog changed during resolution")

// admissionGroupKey carries the authentication-loaded group into admission
// resolution so the request does not re-read the same row. Only attached for
// the first resolution attempt; retries after a revision race read live.
type admissionGroupKey struct{}

func admissionGroupFromContext(ctx context.Context, groupID int64) *Group {
	group, _ := ctx.Value(admissionGroupKey{}).(*Group)
	if group == nil || group.ID != groupID {
		return nil
	}
	return group
}

type visibleModelRevisionKey struct{}
type visibleModelRevision struct {
	generation      int64
	authoritative   bool
	channels        *ChannelService
	channelSnapshot *channelCache
}

func (r *VisibleModelResolver) freeze(ctx context.Context) (context.Context, error) {
	return r.freezeMode(ctx, false)
}

// freezeMode 在 replace=true 时强制重新冻结目录版本（忽略已存在的 revision），
// 供目录版本竞态后的有限次重试使用；快照也一并重读，避免用旧快照对比新版本。
func (r *VisibleModelResolver) freezeMode(ctx context.Context, replace bool) (context.Context, error) {
	if r == nil || r.gateway == nil {
		return ctx, nil
	}
	if _, ok := r.gateway.accountRepo.(ModelCatalogAccountRepository); !ok {
		return ctx, nil
	}
	if !replace {
		if _, ok := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision); ok {
			return ctx, nil
		}
	}
	generation := int64(0)
	authoritative := false
	if replace {
		// Replace the entire same-key policy, never an anonymous subset of it.
		if _, attached := ctx.Value(visibleModelPolicyKey{}).([]string); attached {
			access, known := ctx.Value(authenticatedModelAccessKey{}).(authenticatedModelAccess)
			if !known || access.keyID <= 0 {
				return ctx, ErrVisibleModelRevisionChanged
			}
			snapshot, readErr := access.reader.ReadModelAccessSnapshot(ctx, access.keyID)
			if readErr != nil {
				return ctx, readErr
			}
			if err := access.authorize(ctx, nil, false); err != nil {
				return ctx, err
			}
			ctx = withModelAccessSnapshot(ctx, snapshot)
		} else if reader, ok := r.gateway.accountRepo.(ModelAccessPolicyReader); ok {
			snapshot, readErr := reader.ReadModelAccessSnapshot(ctx, 0)
			if readErr != nil {
				return ctx, readErr
			}
			ctx = context.WithValue(ctx, modelAccessSnapshotKey{}, snapshot)
		}
		ctx = context.WithValue(ctx, admissionGroupKey{}, (*Group)(nil))
		ctx = context.WithValue(ctx, catalogGroupSnapshotKey{}, struct{}{})
	} else if _, loaded := ctx.Value(modelAccessSnapshotKey{}).(ModelAccessSnapshot); !loaded {
		if reader, ok := r.gateway.accountRepo.(ModelAccessPolicyReader); ok {
			snapshot, readErr := reader.ReadModelAccessSnapshot(ctx, 0)
			if readErr != nil {
				return ctx, readErr
			}
			ctx = context.WithValue(ctx, modelAccessSnapshotKey{}, snapshot)
		}
	}
	// An access snapshot is generation-fenced at read time; when it is known,
	// anchor this freeze to it instead of probing the generation again. Any
	// drift since the snapshot read is still caught by validate() before the
	// response completes, which retries with a freshly read snapshot.
	if snapshot, ok := ctx.Value(modelAccessSnapshotKey{}).(ModelAccessSnapshot); ok && snapshot.RevisionKnown {
		if _, readerOK := r.gateway.accountRepo.(ModelCatalogGenerationReader); readerOK {
			generation, authoritative = snapshot.Generation, true
		}
	}
	if !authoritative {
		var err error
		generation, authoritative, err = modelCatalogGeneration(ctx, r.gateway.accountRepo, "catalog")
		if err != nil {
			return ctx, err
		}
	}
	ctx = WithModelRegistrySnapshot(ctx, ModelRegistrySnapshotFromContext(ctx))
	if snapshot, ok := ctx.Value(modelAccessSnapshotKey{}).(ModelAccessSnapshot); ok && snapshot.RevisionKnown && snapshot.Generation != generation {
		return ctx, ErrVisibleModelRevisionChanged
	}
	revision := visibleModelRevision{generation: generation, authoritative: authoritative}
	if channels := r.gateway.channelService; channels != nil {
		// Reuse only immutable channel evidence within this projection. The
		// generation is still read before and after the complete response, and
		// user/Key authorization is never shared between requests. Clear an old
		// projection revision when retrying so its channel snapshot is not reused.
		readContext := context.WithValue(ctx, visibleModelRevisionKey{}, visibleModelRevision{})
		snapshot, readErr := channels.loadCache(readContext)
		if readErr != nil {
			return ctx, readErr
		}
		revision.channels, revision.channelSnapshot = channels, snapshot
	}
	return context.WithValue(ctx, visibleModelRevisionKey{}, revision), nil
}

func (r *VisibleModelResolver) validate(ctx context.Context) error {
	if r == nil || r.gateway == nil {
		return nil
	}
	revision, ok := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision)
	if !ok || !revision.authoritative {
		return nil
	}
	generation, _, err := modelCatalogGeneration(ctx, r.gateway.accountRepo, "catalog")
	if err != nil {
		return err
	}
	if generation != revision.generation {
		return ErrVisibleModelRevisionChanged
	}
	return nil
}

func (r *VisibleModelResolver) Resolve(ctx context.Context, groupID *int64, platform string) (VisibleModelSet, error) {
	return r.resolve(ctx, groupID, platform, nil)
}

func (s *GatewayService) VisibleModels(ctx context.Context, groupID *int64, platform string) (VisibleModelSet, error) {
	return (&VisibleModelResolver{gateway: s}).Resolve(ctx, groupID, platform)
}

// VisibleModelsWithMetadata returns safe-membership evidence and raw internal
// specifications from the same read/revision. Protocol serializers must project
// their public field whitelist; these specifications are not a public DTO.
// For each public name, metadata and Bindings have matching indexes. Action
// serializers must pair each specification with that binding's endpoint before
// combining SupportedMethods across exits (notably Gemini countTokens).
func (s *GatewayService) VisibleModelsWithMetadata(ctx context.Context, groupID *int64, platform string) (VisibleModelSet, map[string][]UpstreamModelMetadata, error) {
	return s.VisibleModelsWithMetadataForDetail(ctx, groupID, platform, "")
}

// VisibleModelsWithMetadataForDetail keeps the full catalog and resolves an
// alias using the original spelling of the requested detail.
func (s *GatewayService) VisibleModelsWithMetadataForDetail(ctx context.Context, groupID *int64, platform, detailModel string) (VisibleModelSet, map[string][]UpstreamModelMetadata, error) {
	metadata := make(map[string][]UpstreamModelMetadata)
	resolver := VisibleModelResolver{gateway: s, detailModel: detailModel}
	view, err := resolver.resolve(ctx, groupID, platform, metadata)
	if err != nil {
		return VisibleModelSet{}, nil, err
	}
	return view, metadata, nil
}

// visibleModelInputMetadata projects only the requested public model. Keep the
// catalog's membership rules and endpoint union: input admission historically
// accepts a requirement supported by any visible binding, not just one action.
func (s *GatewayService) visibleModelInputMetadata(ctx context.Context, groupID *int64, platform, model string) ([]UpstreamModelMetadata, error) {
	metadata := make(map[string][]UpstreamModelMetadata)
	_, err := (&VisibleModelResolver{gateway: s}).resolveScoped(ctx, groupID, platform, metadata, &model)
	if err != nil {
		return nil, err
	}
	return metadata[model], nil
}

// visibleModelResolveMaxAttempts bounds retries when the visible model catalog
// revision moves mid-resolution (e.g. a concurrent upstream catalog refresh
// publishes a new generation). Only the resolver that froze the revision itself
// retries; nested callers under an outer freeze keep fail-fast consistency.
const visibleModelResolveMaxAttempts = 3

func (r *VisibleModelResolver) resolve(ctx context.Context, groupID *int64, platform string, metadata map[string][]UpstreamModelMetadata, mixedOnly ...bool) (VisibleModelSet, error) {
	return r.resolveScoped(ctx, groupID, platform, metadata, nil, mixedOnly...)
}

func (r *VisibleModelResolver) resolveScoped(ctx context.Context, groupID *int64, platform string, metadata map[string][]UpstreamModelMetadata, requestedModel *string, mixedOnly ...bool) (VisibleModelSet, error) {
	view := VisibleModelSet{FullyEnumerable: true, Bindings: make(map[string][]AccountModelBinding), ExecutableEndpoints: make(map[string][]string)}
	_, preFrozen := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision)
	if r == nil || r.gateway == nil {
		return view, nil
	}
	access, authenticated := ctx.Value(authenticatedModelAccessKey{}).(authenticatedModelAccess)
	_, policyAttached := ctx.Value(visibleModelPolicyKey{}).([]string)
	maxAttempts := visibleModelResolveMaxAttempts
	if authenticated {
		// The first freeze uses the attached snapshot. Share its consumed retry
		// budget so attach races followed by resolution races still total three.
		maxAttempts -= access.attachmentAttempts - 1
	}
	var err error
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return VisibleModelSet{}, err
		}
		ctx, err = r.freezeMode(ctx, attempt > 1)
		if err == nil {
			view.Models, err = r.gateway.resolveVisibleModelIDs(ctx, groupID, platform, metadata, &view, requestedModel, r.detailModel, mixedOnly...)
		}
		if err == nil && authenticated && (attempt > 1 || access.attachmentAttempts > 1) {
			// Revocation can also land while the replacement account view loads.
			// Do not publish it under an old user or routing-group authorization.
			err = access.authorize(ctx, groupID, true)
		}
		// Both catalog panel callers validate the complete batch before returning it.
		_, panelRead := ctx.Value(catalogGroupSnapshotKey{}).(*catalogGroupSnapshot)
		validateErr := err
		if validateErr == nil && !panelRead {
			validateErr = r.validate(ctx)
		}
		if err := ctx.Err(); err != nil {
			return VisibleModelSet{}, err
		}
		if validateErr == nil {
			break
		}
		if preFrozen || (policyAttached && !authenticated) || attempt >= maxAttempts || !errors.Is(validateErr, ErrVisibleModelRevisionChanged) || errors.Is(validateErr, context.Canceled) || errors.Is(validateErr, context.DeadlineExceeded) {
			return VisibleModelSet{}, validateErr
		}
		// 上一次尝试可能已部分填充 Bindings/ExecutableEndpoints/metadata，重算前清空。
		view.Bindings = make(map[string][]AccountModelBinding)
		view.ExecutableEndpoints = make(map[string][]string)
		view.FullyEnumerable = true
		view.Aliases = nil
		for key := range metadata {
			delete(metadata, key)
		}
	}
	revision, _ := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision)
	view.Revision = fmt.Sprintf("%d:%s", revision.generation, ModelRegistrySnapshotFromContext(ctx).Version())
	return view, nil
}

// A mapping target is private unless explicitly also declared as a public key.
func internalMappedTarget(account *Account, model string) bool {
	if selection := account.restrictedPublicModels(); selection != nil {
		return selection.targets[model] && !selection.allows(account, model, false)
	}
	mapping := configuredModelMapping(account)
	if _, public := mapping[model]; public {
		return false
	}
	for alias, target := range mapping {
		if alias != model && target == model {
			return true
		}
	}
	return false
}

func (s *GatewayService) resolveVisibleModelIDs(ctx context.Context, groupID *int64, platform string, metadata map[string][]UpstreamModelMetadata, view *VisibleModelSet, requestedModel *string, detailModel string, mixedOnly ...bool) ([]string, error) {
	if s == nil {
		return nil, nil
	}
	reader, ok := s.accountRepo.(ModelCatalogAccountRepository)
	if !ok {
		return nil, nil
	}
	platforms := []string{platform}
	if platform == "" || platform == PlatformComposite {
		platforms = domain.ConcretePlatforms()
	} else if !domain.IsConcretePlatform(platform) {
		return []string{}, nil
	}
	var accounts []Account
	var err error
	batch, batched := ctx.Value(catalogGroupSnapshotKey{}).(*catalogGroupSnapshot)
	if batched && groupID != nil {
		accounts = append([]Account(nil), batch.accounts[*groupID]...)
	} else {
		includeGrouped := s.cfg != nil && s.cfg.RunMode == "simple"
		accounts, err = s.catalogReadAccounts(ctx, fmt.Sprintf("group:%v:platforms:%v:simple:%t", catalogGroupID(groupID), platforms, includeGrouped), func() ([]Account, error) {
			return reader.ListModelCatalogAccounts(ctx, groupID, platforms, includeGrouped)
		})
		if err != nil {
			return []string{}, err
		}
	}
	candidates := make(map[string]struct{})
	// Still inspect declarations to preserve finite membership and private
	// target hiding. Only selected candidates need endpoint binding resolution.
	addCandidate := func(model string) {
		if requestedModel == nil || model == *requestedModel {
			candidates[model] = struct{}{}
		}
	}
	privateTargets := make(map[string]bool)
	explicitPublicNames := make(map[string]bool)
	var aliasOwners map[string]string
	var routeNames map[string]bool
	for i := range accounts {
		account := &accounts[i]
		if len(mixedOnly) > 0 && mixedOnly[0] && account.Platform == PlatformAntigravity && !account.IsMixedSchedulingEnabled() {
			continue
		}
		catalog := account.EffectiveUpstreamModelCatalogForCredentialAccount(account.modelCatalogCredentialAccount)
		if catalog == nil {
			continue
		}
		for _, member := range catalog.EligibleModels {
			if !internalMappedTarget(account, member.ID) {
				addCandidate(member.ID)
			}
		}
		names, _ := account.ConfiguredPublicModelNames()
		for _, alias := range names {
			if strings.Contains(alias, "*") {
				view.FullyEnumerable = false
			} else {
				addCandidate(alias)
				explicitPublicNames[alias] = true
			}
		}
	}
	var group *Group
	if batched && groupID != nil {
		group = batch.groups[*groupID]
	} else if groupID != nil && s.groupRepo != nil {
		group = admissionGroupFromContext(ctx, *groupID)
		if group == nil {
			group, err = s.groupRepo.GetByIDLite(ctx, *groupID)
			if err != nil {
				return []string{}, err
			}
		}
	}
	if group != nil {
		for _, model := range group.ModelAllowlist.Models {
			if !strings.Contains(model, "*") {
				addCandidate(model)
			}
		}
	}
	if groupID != nil && s.channelService != nil {
		channels, err := s.channelService.loadCache(ctx)
		if err != nil {
			return []string{}, err
		}
		for key, entries := range channels.wildcardMappingByGP {
			if key.groupID == *groupID && len(entries) > 0 && (platform == PlatformComposite || platform == "" || key.platform == platform) {
				view.FullyEnumerable = false
				for _, entry := range entries {
					if entry.target != "" {
						privateTargets[entry.target] = true
					}
				}
			}
		}
		for key, target := range channels.mappingByGroupModel {
			if key.groupID == *groupID && (platform == PlatformComposite || platform == "" || key.platform == platform) {
				addCandidate(key.model)
				explicitPublicNames[key.model] = true
				if key.model != target {
					privateTargets[target] = true
				}
			}
		}
	}
	resolver := s.compositeResolver
	if platform == PlatformComposite {
		if groupID == nil {
			return []string{}, nil
		}
		if resolver == nil {
			resolver = &CompositeRouteResolver{}
		}
		// Ownership and membership must use the same scoped catalog snapshot.
		// Scheduling reads would add a query per model/endpoint and let transient
		// cooldowns or concurrent refreshes change this persistent public view.
		resolverCopy := *resolver
		ownershipByModel := make(map[string]CompositeModelOwnership)
		resolverCopy.modelOwnershipResolver = func(_ context.Context, _ int64, model string) (CompositeModelOwnership, error) {
			if ownership, found := ownershipByModel[model]; found {
				return ownership, nil
			}
			owners := make(map[CompositeModelOwnership]struct{})
			for _, account := range accounts {
				platform := domain.CanonicalPlatform(strings.TrimSpace(account.Platform))
				if !isConcreteRequestPlatform(platform) || !explicitModelMappingClaims(account, model) {
					continue
				}
				accountType := ""
				if account.IsBedrock() || account.IsVertexServiceAccount() {
					accountType = account.Type
				}
				owners[CompositeModelOwnership{TargetPlatform: platform, AccountType: accountType}] = struct{}{}
			}
			ownership := CompositeModelOwnership{Ambiguous: len(owners) > 1}
			if len(owners) == 1 {
				for owner := range owners {
					ownership = owner
					ownership.Matched = true
				}
			}
			ownershipByModel[model] = ownership
			return ownership, nil
		}
		resolver = &resolverCopy
		if resolver.repo != nil {
			routes, err := catalogGroupRoutes(ctx, resolver.repo, *groupID, false)
			if err != nil {
				return []string{}, err
			}
			copy := *resolver
			copy.repo = newGatewayCatalogRoutes(resolver.repo, routes)
			resolver = &copy
			for _, route := range routes {
				if route.MatchType != CompositeRouteMatchExact {
					view.FullyEnumerable = false
					if route.UpstreamModel != "" {
						privateTargets[route.UpstreamModel] = true
					}
				}
				if route.MatchType == CompositeRouteMatchExact {
					addCandidate(route.PublicModel)
					explicitPublicNames[route.PublicModel] = true
					if routeNames == nil {
						routeNames = make(map[string]bool)
					}
					routeNames[route.PublicModel] = true
					for _, alias := range route.Aliases {
						if !compositeAliasMatches(route, alias) {
							continue
						}
						key := strings.ToLower(alias)
						if aliasOwners == nil {
							aliasOwners = make(map[string]string)
						}
						aliasOwners[key] = route.PublicModel
						if requestedModel == nil {
							if detailModel != "" && strings.EqualFold(detailModel, alias) {
								addCandidate(detailModel)
							} else {
								addCandidate(key)
							}
						} else if strings.EqualFold(*requestedModel, alias) {
							addCandidate(*requestedModel)
						}
					}
					if route.UpstreamModel != route.PublicModel && route.UpstreamModel != "" {
						privateTargets[route.UpstreamModel] = true
					}
				}
			}
		}
	}
	result := make([]string, 0, len(candidates))
	// Decode each account's stored specification snapshot at most once. Reads
	// never refresh upstream facts, parse public registries, or persist anything.
	var specifications map[int64]*UpstreamModelMetadataSnapshot
	var profiles map[int64]string
	if metadata != nil {
		specifications = make(map[int64]*UpstreamModelMetadataSnapshot, len(accounts))
		profiles = make(map[int64]string, len(accounts))
		for index := range accounts {
			account := &accounts[index]
			if !account.IsShadow() {
				specifications[account.ID] = account.GetUpstreamModelMetadataSnapshot()
				profiles[account.ID] = resolveCapabilityProfile(account)
			}
		}
	}
	// Reuse the same platform prefilter for all endpoints. ResolveAccountModelBinding
	// still enforces hosted identity, key policy, model restrictions and endpoint.
	type admissionPlatform struct{ platform, accountType string }
	byPlatform := make(map[admissionPlatform][]int)
	all := make([]int, len(accounts))
	for i := range accounts {
		all[i] = i
	}
	ctx = context.WithValue(ctx, visiblePolicyMemoKey{}, make(map[string]bool, len(candidates)))
	var allowName func(string) bool
	if group != nil && group.ModelAllowlistEnabled() {
		allowName = group.ModelAllowlist.compileForCatalog()
	}
models:
	for model := range candidates {
		aliasKey := strings.ToLower(model)
		_, aliasDeclared := aliasOwners[aliasKey]
		aliasOnly := requestedModel == nil && aliasDeclared && !routeNames[model]
		if aliasOnly {
			aliasCandidate := aliasKey
			if detailModel != "" && strings.EqualFold(detailModel, model) {
				aliasCandidate = detailModel
			}
			if model != aliasCandidate {
				continue
			}
		}
		if strings.ContainsAny(model, "*?") || (privateTargets[model] && !explicitPublicNames[model] && !aliasDeclared) {
			continue
		}
		if !visibleModelPolicyAllows(ctx, model) {
			continue
		}
		if allowName != nil && !allowName(model) {
			continue
		}
		supported := false
		for _, endpoint := range []string{CompositeRouteEndpointResponses, CompositeRouteEndpointChatCompletions, CompositeRouteEndpointMessages, CompositeRouteEndpointCountTokens, CompositeRouteEndpointGemini, CompositeRouteEndpointEmbeddings, CompositeRouteEndpointImages, "speech", "transcriptions", "rerank", string(OpenAIEndpointCapabilityLive), string(OpenAIEndpointCapabilityAlphaSearch), string(OpenAIEndpointCapabilityGrokMediaGeneration)} {
			routeCtx := ctx
			var targets []CompositeRouteTarget
			if platform == PlatformComposite {
				decision, err := resolver.Resolve(ctx, *groupID, model, endpoint)
				if err != nil {
					return []string{}, err
				}
				if !decision.Matched || (aliasOnly && decision.RequestedAlias == "") {
					continue
				}
				routeCtx = WithCompositeRouteDecision(ctx, decision)
				if decision.Route != nil && (len(decision.Route.Aliases) > 0 || len(decision.Targets) > 1) {
					targets = decision.Targets
				}
			}
			for targetIndex := 0; targetIndex < max(1, len(targets)); targetIndex++ {
				candidateCtx := routeCtx
				if len(targets) > 0 {
					candidateCtx = WithCompositeTargetSelectionContext(routeCtx, targets[targetIndex])
				}
				indices := all
				if targetPlatform, ok := ResolvedTargetPlatformFromContext(candidateCtx); ok {
					var found bool
					identity := admissionPlatform{targetPlatform, RequiredRouteAccountType(candidateCtx)}
					indices, found = byPlatform[identity]
					if !found {
						for i := range accounts {
							if accounts[i].MatchesPlatform(identity.platform, identity.accountType) {
								indices = append(indices, i)
							}
						}
						byPlatform[identity] = indices
					}
					if len(indices) == 0 {
						continue
					}
				}
				lookupModel := model
				if resolved, ok := ResolvedUpstreamModelFromContext(candidateCtx); ok {
					lookupModel = resolved
				}
				if s.channelService != nil && groupID != nil {
					mapping := s.channelService.ResolveChannelMapping(candidateCtx, *groupID, lookupModel)
					if mapping.Mapped {
						candidateCtx = WithOpenAIForwardModel(candidateCtx, mapping.MappedModel, false)
					}
				}
				for _, i := range indices {
					account := &accounts[i]
					if len(targets) > 0 && !compositeTargetAllowsAccount(targets[targetIndex], account) {
						continue
					}
					if len(mixedOnly) > 0 && mixedOnly[0] && account.Platform == PlatformAntigravity && !account.IsMixedSchedulingEnabled() {
						continue
					}
					options := AccountModelBindingOptions{Endpoint: endpoint, CredentialAccount: account.modelCatalogCredentialAccount}
					if group != nil && endpoint == CompositeRouteEndpointMessages {
						options.MessagesDispatchModel = group.ResolveMessagesDispatchModel(model)
					}
					binding := ResolveAccountModelBinding(candidateCtx, account, model, options)
					if binding.Supported {
						if aliasOnly {
							// Only a bound alias route can produce a detail lookup.
							if view.Aliases == nil {
								view.Aliases = make(map[string]string)
							}
							view.Aliases[aliasKey] = binding.PublicModel
							continue models
						}
						view.Bindings[model] = append(view.Bindings[model], binding)
						supported = true
						view.ExecutableEndpoints[model] = append(view.ExecutableEndpoints[model], endpoint)
					}
				}
			}
		}
		if supported {
			view.ExecutableEndpoints[model] = dedupeAndSortModelIDs(view.ExecutableEndpoints[model])
			if metadata != nil {
				bindings := view.Bindings[model]
				projections := make([]UpstreamModelMetadata, len(bindings))
				for index, binding := range bindings {
					projection := UpstreamModelMetadata{}
					if snapshot := specifications[binding.AccountID]; snapshot != nil {
						candidate := snapshot.Models[binding.UpstreamModel]
						if candidate.ProviderProfile != "" && candidate.ProviderProfile == profiles[binding.AccountID] {
							projection = candidate
						}
					}
					projections[index] = visibleModelMetadata(ModelRegistrySnapshotFromContext(ctx), profiles[binding.AccountID], binding.UpstreamModel, projection)
				}
				metadata[model] = projections
			}
			result = append(result, model)
		}
	}
	sort.Strings(result)
	// Old snapshots may contain a literal name and a folded alias for it.
	// Preserve both entries in the full index. Detail requests have already
	// resolved their original spelling against the selected route above.
	if requestedModel == nil && detailModel == "" {
		snapshot, _ := ModelAccessFromContext(ctx)
		for alias, name := range aliasOwners {
			if !routeNames[alias] || len(view.Bindings[name]) == 0 || !visibleModelPolicyAllows(ctx, alias) ||
				snapshot.excludesCompositeAlias(alias, nil) || (allowName != nil && !allowName(alias)) {
				continue
			}
			if view.Aliases == nil {
				view.Aliases = make(map[string]string)
			}
			view.Aliases[alias] = name
		}
	}
	for alias, name := range view.Aliases {
		if len(view.Bindings[name]) == 0 {
			delete(view.Aliases, alias)
		}
	}
	if len(view.Aliases) == 0 {
		view.Aliases = nil
	}
	return result, nil
}

// Reuse the existing resolver against this projection's single route snapshot.
type gatewayCatalogRoutes struct {
	CompositeModelRouteRepository
	routes []CompositeModelRoute
	byName map[string][]CompositeModelRoute
	prefix []CompositeModelRoute
}

// Index only the immutable per-group snapshot. Keep the existing matcher as
// the authority for exact case, aliases, endpoint precedence and priorities.
func newGatewayCatalogRoutes(repo CompositeModelRouteRepository, routes []CompositeModelRoute) gatewayCatalogRoutes {
	index := gatewayCatalogRoutes{CompositeModelRouteRepository: repo, routes: routes, byName: make(map[string][]CompositeModelRoute)}
	for _, route := range routes {
		if normalizeCompositeRouteMatchType(route.MatchType) == CompositeRouteMatchPrefix {
			index.prefix = append(index.prefix, route)
			continue
		}
		key := strings.ToLower(strings.TrimSpace(route.PublicModel))
		index.byName[key] = append(index.byName[key], route)
		for _, alias := range route.Aliases {
			key := strings.ToLower(strings.TrimSpace(alias))
			index.byName[key] = append(index.byName[key], route)
		}
	}
	return index
}

func (r gatewayCatalogRoutes) match(model, endpoint string) (CompositeModelRoute, bool) {
	if route, ok := matchCompositeRoute(r.byName[strings.ToLower(model)], model, endpoint); ok {
		return route, true
	}
	return matchCompositeRoute(r.prefix, model, endpoint)
}

func (r gatewayCatalogRoutes) ListByGroup(context.Context, int64, bool) ([]CompositeModelRoute, error) {
	return r.routes, nil
}

func panelModelVisible(ctx context.Context, group *Group, model string, visible map[int64]map[string]bool) bool {
	if group == nil || !visibleModelPolicyAllows(ctx, model) || !group.ModelAllowlist.Allows(model) {
		return false
	}
	if members, resolved := visible[group.ID]; resolved {
		return members[model]
	}
	return true // legacy test adapters without a catalog repository
}

func catalogGroupID(groupID *int64) string {
	if groupID == nil {
		return "ungrouped"
	}
	return fmt.Sprint(*groupID)
}

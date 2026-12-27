package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/xai"
)

type catalogPanels struct {
	channels         []Channel
	groups           []Group
	visible          map[int64]map[string]bool
	observations     map[int64]map[string][]UpstreamModelMetadata
	bindings         map[int64]map[string][]PlazaCatalogBinding
	incompleteGroups map[int64]bool
}

// acquireCatalogPanels freezes the existing resolver and scopes the group
// selection before preloading any account or model evidence.
func acquireCatalogPanels(ctx context.Context, resolver *VisibleModelResolver, channels ChannelRepository, groups GroupRepository, permitted func(Group) bool, selection *PlazaCatalogSelection) (context.Context, catalogPanels, error) {
	var out catalogPanels
	ctx, err := resolver.freeze(ctx)
	if err != nil {
		return ctx, out, err
	}
	out.channels, err = channels.ListAll(ctx)
	if err != nil {
		return ctx, out, fmt.Errorf("list channels: %w", err)
	}
	active, err := groups.ListActive(ctx)
	if err != nil {
		return ctx, out, fmt.Errorf("list active groups: %w", err)
	}
	out.groups = make([]Group, 0, len(active))
	for _, group := range active {
		if permitted == nil || permitted(group) {
			out.groups = append(out.groups, group)
		}
	}
	ctx, err = plazaVisibleModelsForGroups(ctx, resolver, &out, selection)
	return ctx, out, err
}

type catalogPriceAccountsKey struct{}

// Free-lane checks need the account's own discovery evidence. Keep it within
// one catalog read, including when an unchanged group inventory is reused.
type catalogPriceAccounts struct {
	mu   sync.Mutex
	byID map[int64]*Account
}

func (s *ModelPlazaService) FreezeCatalogRead(ctx context.Context) (context.Context, error) {
	ctx, err := s.catalogResolver().freeze(ctx)
	if err != nil {
		return ctx, err
	}
	if s.billingService != nil && GatewayRequestPlanFromContext(ctx) == nil {
		registry := ModelRegistrySnapshotFromContext(ctx)
		var plan *GatewayRequestPlan
		ctx, plan = captureGatewayRequestPlan(ctx, GatewayRequestSpec{PricingAt: catalogReadTime(ctx)}, nil, s.billingService, nil)
		plan.registrySnapshot, plan.spec.ModelVersion = registry, registry.Version()
		if plan.billing != s.billingService && plan.billing.pricingService != nil {
			plan.billing.pricingService.registrySnapshot = registry
		}
		ctx = WithModelRegistrySnapshot(ctx, registry)
	}
	accounts := &catalogPriceAccounts{byID: make(map[int64]*Account)}
	return context.WithValue(ctx, catalogPriceAccountsKey{}, accounts), nil
}

func (s *ModelPlazaService) ValidateCatalogRead(ctx context.Context) error {
	return s.catalogResolver().validate(ctx)
}

func CatalogReadGeneration(ctx context.Context) (int64, bool) {
	revision, _ := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision)
	return revision.generation, revision.authoritative
}

type catalogReadTimeKey struct{}

func WithCatalogReadTime(ctx context.Context, now time.Time) context.Context {
	return context.WithValue(ctx, catalogReadTimeKey{}, now)
}

func catalogReadTime(ctx context.Context) time.Time {
	if now, ok := ctx.Value(catalogReadTimeKey{}).(time.Time); ok {
		return now
	}
	return time.Now().UTC()
}

func (s *ModelPlazaService) CatalogPriceRevision() string {
	prices := s.pricingService
	if s.billingService != nil && s.billingService.pricingService != nil {
		prices = s.billingService.pricingService
	}
	if prices == nil {
		return ""
	}
	prices.mu.RLock()
	defer prices.mu.RUnlock()
	return fmt.Sprintf("%s:%s", prices.localHash, prices.customFilesHash)
}

// ModelCatalogBatchAccountRepository keeps group membership on each account so
// shared accounts are decoded once, without broadening the requested group set.
type ModelCatalogBatchAccountRepository interface {
	ListModelCatalogAccountsForGroups(context.Context, []int64) ([]Account, error)
}

type catalogReadEvidence struct {
	publicModels *restrictedPublicModels
	bindings     accountBindingMemo
	implemented  map[string][][]string
	discovered   map[string]bool
	catalog      *AccountModelCatalogSnapshot
	state        AccountModelCatalogState
	mapping      map[string]string
	members      map[string][]AccountCatalogModel
}

type catalogGroupSnapshotKey struct{}
type catalogGroupSnapshot struct {
	accounts map[int64][]Account
	groups   map[int64]*Group
	routes   map[int64][]CompositeModelRoute
}

type catalogRouteBatchReader interface {
	ListByGroups(context.Context, []int64, bool) ([]CompositeModelRoute, error)
}

func catalogGroupRoutes(ctx context.Context, repo CompositeModelRouteRepository, groupID int64, includeDisabled bool) ([]CompositeModelRoute, error) {
	batch, ok := ctx.Value(catalogGroupSnapshotKey{}).(*catalogGroupSnapshot)
	if !ok || batch.routes == nil || batch.groups[groupID] == nil {
		return repo.ListByGroup(ctx, groupID, includeDisabled)
	}
	all := batch.routes[groupID]
	if includeDisabled {
		return all, nil
	}
	enabled := make([]CompositeModelRoute, 0, len(all))
	for _, route := range all {
		if route.Enabled {
			enabled = append(enabled, route)
		}
	}
	return enabled, nil
}

// Only private evidence and its bounded computations are shared. Key policy,
// subscription expiry, user prices, input requirements and live availability
// are evaluated anew; endpoint computations are keyed by the request options.
func prepareCatalogReadAccount(account *Account, parent *Account) {
	account.modelCatalogCredentialAccount = parent
	evidence := &catalogReadEvidence{
		publicModels: account.restrictedPublicModels(),
		catalog:      account.EffectiveUpstreamModelCatalogForCredentialAccount(parent),
		state:        account.ModelCatalogState(),
		mapping:      configuredModelMapping(account),
		members:      make(map[string][]AccountCatalogModel),
		implemented:  make(map[string][][]string),
		discovered:   make(map[string]bool),
	}
	if evidence.catalog != nil {
		for _, model := range evidence.catalog.DiscoveredModels {
			evidence.discovered[model] = true
		}
		for _, member := range evidence.catalog.EligibleModels {
			model := member.ID
			if hasLegacyModelCatalogEvidence(evidence.catalog, member) {
				model = legacyModelCatalogWireModel(account, model)
			}
			evidence.members[model] = append(evidence.members[model], member)
			evidence.implemented[model] = append(evidence.implemented[model], accountCatalogModelEndpoints(account, member.ID, UpstreamModelMetadata{SupportedMethods: member.Endpoints}))
		}
	}
	account.GetModelMapping()
	account.GetUpstreamModelMetadataSnapshot()
	account.modelCatalogReadEvidence = evidence
}

func (gateway *GatewayService) catalogReadAccounts(ctx context.Context, key string, read func() ([]Account, error)) ([]Account, error) {
	revision, frozen := ctx.Value(visibleModelRevisionKey{}).(visibleModelRevision)
	workspace, scoped := domain.WorkspaceScope(ctx)
	cacheKey := fmt.Sprintf("catalog-evidence:%t:%d:%d:%s:%d:%s", scoped, workspace, revision.generation, ModelRegistrySnapshotFromContext(ctx).Version(), xai.RuntimeModelMappingVersion(), key)
	load := func() ([]Account, error) {
		accounts, err := read()
		if err != nil {
			return nil, err
		}
		parents := make(map[int64]*Account)
		// The batch SQL also returns credential owners, including owners that
		// have no membership in the visible groups.
		for index := range accounts {
			if !accounts[index].IsShadow() {
				prepareCatalogReadAccount(&accounts[index], nil)
				parents[accounts[index].ID] = &accounts[index]
			}
		}
		prepared := make([]Account, 0, len(accounts))
		for index := range accounts {
			account := &accounts[index]
			var parent *Account
			if account.IsShadow() {
				var loaded bool
				parent, loaded = parents[*account.ParentAccountID]
				if !loaded {
					parent, err = loadCatalogCredentialAccount(ctx, gateway.accountRepo, account)
					if err != nil {
						if !errors.Is(err, ErrAccountNotFound) {
							return nil, err
						}
						// Match the existing list behavior: a missing owner
						// makes only that shadow ineligible.
						parents[*account.ParentAccountID] = nil
						continue
					}
					if parent != nil {
						prepareCatalogReadAccount(parent, nil)
					}
					parents[*account.ParentAccountID] = parent
				}
			}
			if account.modelCatalogReadEvidence == nil {
				prepareCatalogReadAccount(account, parent)
			}
			prepared = append(prepared, *account)
		}
		if err := (&VisibleModelResolver{gateway: gateway}).validate(ctx); err != nil {
			return nil, err
		}
		return prepared, nil
	}
	// Legacy adapters without an authoritative generation cannot safely share.
	if !frozen || !revision.authoritative || gateway.modelsListCache == nil {
		return load()
	}
	if cached, found := gateway.modelsListCache.Get(cacheKey); found {
		cachedAccounts, _ := cached.([]Account)
		return append([]Account(nil), cachedAccounts...), nil
	}
	result := gateway.catalogSnapshotFlight.DoChan(cacheKey, func() (any, error) {
		if cached, found := gateway.modelsListCache.Get(cacheKey); found {
			return cached, nil
		}
		accounts, err := load()
		if err != nil {
			return nil, err
		}
		// TTL bounds memory only. Every request verifies the database generation;
		// account expiry is checked during every binding, even with a warm snapshot.
		expiration := time.Minute
		now := time.Now()
		for _, account := range accounts {
			for _, declaration := range account.ModelAvailabilityDeclarations() {
				for _, boundary := range []*time.Time{&declaration.ConfirmedAt, declaration.ExpiresAt} {
					if boundary != nil && boundary.After(now) && boundary.Sub(now) < expiration {
						expiration = boundary.Sub(now)
					}
				}
			}
		}
		gateway.modelsListCache.Set(cacheKey, accounts, expiration)
		return accounts, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case completed := <-result:
		if completed.Err != nil {
			return nil, completed.Err
		}
		completedAccounts, _ := completed.Val.([]Account)
		return append([]Account(nil), completedAccounts...), nil
	}
}

func (resolver *VisibleModelResolver) preloadCatalogGroups(ctx context.Context, groups []Group) (context.Context, error) {
	if resolver == nil || resolver.gateway == nil {
		return ctx, nil
	}
	reader, supported := resolver.gateway.accountRepo.(ModelCatalogBatchAccountRepository)
	if !supported {
		return ctx, nil
	}
	groupIDs := make([]int64, 0, len(groups))
	var compositeIDs []int64
	snapshot := &catalogGroupSnapshot{accounts: make(map[int64][]Account), groups: make(map[int64]*Group)}
	for index := range groups {
		group := &groups[index]
		groupIDs = append(groupIDs, group.ID)
		snapshot.groups[group.ID] = group
		if group.Platform == PlatformComposite {
			compositeIDs = append(compositeIDs, group.ID)
		}
	}
	sort.Slice(groupIDs, func(first, second int) bool { return groupIDs[first] < groupIDs[second] })
	accounts, err := resolver.gateway.catalogReadAccounts(ctx, fmt.Sprintf("groups:%v", groupIDs), func() ([]Account, error) {
		return reader.ListModelCatalogAccountsForGroups(ctx, groupIDs)
	})
	if err != nil {
		return ctx, err
	}
	for _, account := range accounts {
		if !account.IsActive() || !account.Schedulable {
			continue
		}
		for _, groupID := range account.GroupIDs {
			group, requested := snapshot.groups[groupID]
			if !requested {
				continue
			}
			if required := group.RequiredAccountType(); required != "" && account.Type != required {
				continue
			}
			if group.Platform != "" && group.Platform != PlatformComposite && !account.MatchesPlatform(group.Platform, group.RequiredAccountType()) {
				continue
			}
			snapshot.accounts[groupID] = append(snapshot.accounts[groupID], account)
		}
	}
	if routing := resolver.gateway.compositeResolver; routing != nil && len(compositeIDs) > 0 {
		if reader, ok := routing.repo.(catalogRouteBatchReader); ok {
			routes, err := reader.ListByGroups(ctx, compositeIDs, true)
			if err != nil {
				return ctx, err
			}
			snapshot.routes = make(map[int64][]CompositeModelRoute, len(compositeIDs))
			for _, route := range routes {
				snapshot.routes[route.GroupID] = append(snapshot.routes[route.GroupID], route)
			}
		}
	}
	return context.WithValue(ctx, catalogGroupSnapshotKey{}, snapshot), nil
}

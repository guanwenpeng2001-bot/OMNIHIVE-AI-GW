package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	dbent "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/ent"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	infraerrors "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/errors"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/pagination"
	"github.com/lib/pq"
)

const vendorCatalogRegistryTTL = 6 * time.Hour
const vendorCatalogMaxBodyBytes = 32 << 20
const previewGroupIDBase int64 = 1 << 62

var ErrVendorCatalogSyncConflict = infraerrors.Conflict("VENDOR_CATALOG_SYNC_CONFLICT", "vendor catalog sync is already in progress")

type VendorCatalogSyncOptions struct {
	DryRun       bool
	ForceRefresh bool
}

type VendorCatalogSyncResult struct {
	FreeSelectionsUpdated int `json:"free_selections_updated"`
	committedGeneration   *int64
	DryRun                bool                         `json:"dry_run"`
	Skipped               bool                         `json:"skipped"`
	SkipReason            string                       `json:"skip_reason,omitempty"`
	AggregateGroup        string                       `json:"aggregate_group"`
	GroupsCreated         int                          `json:"groups_created"`
	GroupsUpdated         int                          `json:"groups_updated"`
	RoutesAdded           int                          `json:"routes_added"`
	RoutesUpdated         int                          `json:"routes_updated"`
	RoutesRemoved         int                          `json:"routes_removed"`
	AccountBindingsCount  int                          `json:"account_bindings_changed"`
	ChannelGroupsBound    []string                     `json:"channel_groups_bound,omitempty"`
	PricingRowsAdded      int                          `json:"pricing_rows_added"`
	Groups                []VendorGroupDiff            `json:"groups"`
	PlatformGroups        []VendorPlatformGroupDiff    `json:"platform_groups,omitempty"`
	AccountBindingChanges []VendorAccountBindingChange `json:"account_binding_changes,omitempty"`
	Warnings              []string                     `json:"warnings,omitempty"`
}

type vendorCatalogChannelWriter interface {
	ReadVendorCatalogChannel(context.Context, int64) (*Channel, error)
	AppendVendorCatalogChannel(context.Context, int64, int64, []int64, []VendorPricingCandidate) ([]int64, int, error)
}

type VendorCatalogSyncService struct {
	cfg                *config.Config
	adminSvc           AdminService
	accountRepo        AccountRepository
	groupRepo          GroupRepository
	compositeRouteRepo CompositeModelRouteRepository
	channelSvc         *ChannelService
	channelRepo        ChannelRepository
	entClient          *dbent.Client
	httpClient         *http.Client
	registryURL        string
	labsURL            string
	v2URL              string

	mu             sync.Mutex
	lastSnapshot   map[string]vendorModelsDevProvider
	lastLabs       map[string]vendorModelsDevModel
	lastV2         map[string]vendorModelsDevV2Provider
	lastFetchedAt  time.Time
	nextRunAt      time.Time
	lastGeneration int64
	retryingAt     time.Time
	running        bool
}

func vendorCatalogLabsURL(registryURL string) string {
	if base, ok := strings.CutSuffix(strings.TrimSpace(registryURL), "/api.json"); ok {
		return base + "/models.json"
	}
	return ""
}

func vendorCatalogV2URL(registryURL string) string {
	if base, ok := strings.CutSuffix(strings.TrimSpace(registryURL), "/api.json"); ok {
		return base + "/experimental/v2.0/api.json?type=embedding,image,video,transcription,speech"
	}
	return ""
}

func NewVendorCatalogSyncService(cfg *config.Config, adminSvc AdminService, accountRepo AccountRepository, groupRepo GroupRepository, compositeRouteRepo CompositeModelRouteRepository, channelSvc *ChannelService, channelRepo ChannelRepository, entClient *dbent.Client) *VendorCatalogSyncService {
	return &VendorCatalogSyncService{
		cfg: cfg, adminSvc: adminSvc, accountRepo: accountRepo, groupRepo: groupRepo,
		compositeRouteRepo: compositeRouteRepo, channelSvc: channelSvc, channelRepo: channelRepo, entClient: entClient,
		httpClient: &http.Client{Timeout: 30 * time.Second}, registryURL: modelsDevRegistryURL,
		labsURL: vendorCatalogLabsURL(modelsDevRegistryURL), v2URL: vendorCatalogV2URL(modelsDevRegistryURL),
	}
}

func (s *VendorCatalogSyncService) aggregateGroupName() string {
	if s.cfg != nil {
		if name := strings.TrimSpace(s.cfg.Gateway.VendorCatalogSyncAggregateGroup); name != "" {
			return name
		}
	}
	return "omni-all"
}

func (s *VendorCatalogSyncService) fetchLabsSnapshot(ctx context.Context) map[string]vendorModelsDevModel {
	if strings.TrimSpace(s.labsURL) == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.labsURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ModelCatalogSync/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, vendorCatalogMaxBodyBytes+1))
	if err != nil || len(body) > vendorCatalogMaxBodyBytes {
		return nil
	}
	var labs map[string]vendorModelsDevModel
	if err := json.Unmarshal(body, &labs); err != nil {
		return nil
	}
	return labs
}

func (s *VendorCatalogSyncService) fetchV2Snapshot(ctx context.Context) map[string]vendorModelsDevV2Provider {
	if strings.TrimSpace(s.v2URL) == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.v2URL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ModelCatalogSync/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, vendorCatalogMaxBodyBytes+1))
	if err != nil || len(body) > vendorCatalogMaxBodyBytes {
		return nil
	}
	var v2 map[string]vendorModelsDevV2Provider
	if err := json.Unmarshal(body, &v2); err != nil {
		return nil
	}
	return v2
}

func (s *VendorCatalogSyncService) fetchRegistrySnapshot(ctx context.Context, forceRefresh bool) (map[string]vendorModelsDevProvider, map[string]vendorModelsDevModel, map[string]vendorModelsDevV2Provider, error) {
	s.mu.Lock()
	cached, cachedLabs, cachedV2, cachedAt := s.lastSnapshot, s.lastLabs, s.lastV2, s.lastFetchedAt
	s.mu.Unlock()
	if !forceRefresh && len(cached) > 0 && time.Since(cachedAt) < vendorCatalogRegistryTTL {
		return cached, cachedLabs, cachedV2, nil
	}
	if val := os.Getenv("MODEL_CAPABILITY_OFFLINE"); val == "1" || strings.EqualFold(val, "true") {
		return cached, cachedLabs, cachedV2, errors.New("model registry is offline")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.registryURL, nil)
	if err != nil {
		return cached, cachedLabs, cachedV2, errors.New("invalid registry request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ModelCatalogSync/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return cached, cachedLabs, cachedV2, errors.New("registry request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return cached, cachedLabs, cachedV2, fmt.Errorf("registry returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, vendorCatalogMaxBodyBytes+1))
	if err != nil || len(body) > vendorCatalogMaxBodyBytes {
		return cached, cachedLabs, cachedV2, errors.New("registry response could not be read within the size limit")
	}
	var registry map[string]vendorModelsDevProvider
	if err := json.Unmarshal(body, &registry); err != nil {
		return cached, cachedLabs, cachedV2, errors.New("invalid registry JSON")
	}
	for _, source := range []string{"openai", "anthropic", "google", "deepseek", "openrouter"} {
		if len(registry[source].Models) == 0 {
			return cached, cachedLabs, cachedV2, fmt.Errorf("registry is missing models from %s", source)
		}
	}
	labs := s.fetchLabsSnapshot(ctx)
	v2 := s.fetchV2Snapshot(ctx)
	if len(labs) == 0 || len(v2["openai"].Models) == 0 || len(v2["openrouter"].Models) == 0 {
		// Reconciliation removes obsolete routes. A partial catalog is not
		// evidence that a previously discovered model was retired.
		return cached, cachedLabs, cachedV2, errors.New("vendor or multimodal catalog unavailable; existing routes were kept")
	}
	s.mu.Lock()
	s.lastSnapshot, s.lastLabs, s.lastV2, s.lastFetchedAt = registry, labs, v2, time.Now()
	s.mu.Unlock()
	return registry, labs, v2, nil
}

// Sync reconciles the default workspace, the scope shared by the legacy admin
// route and the background runner. All persisted changes commit together.
func (s *VendorCatalogSyncService) Sync(ctx context.Context, opts VendorCatalogSyncOptions) (*VendorCatalogSyncResult, error) {
	for attempt := 0; ; attempt++ {
		result, err := s.sync(ctx, opts)
		var pgErr *pq.Error
		if !errors.As(err, &pgErr) || (pgErr.Code != "40001" && pgErr.Code != "40P01") {
			return result, err
		}
		if attempt == 2 || ctx.Err() != nil {
			return nil, ErrVendorCatalogSyncConflict
		}
		opts.ForceRefresh = false
	}
}

func (s *VendorCatalogSyncService) sync(ctx context.Context, opts VendorCatalogSyncOptions) (*VendorCatalogSyncResult, error) {
	if err := ValidateSimpleModeGroupOperation(s.cfg, AdminGroupOperationCompositeRoute); err != nil {
		return nil, err
	}
	workspaceID, err := domain.ResolveDefaultWorkspaceID(ctx, s.entClient)
	if err != nil {
		return nil, fmt.Errorf("resolve vendor catalog workspace: %w", err)
	}
	if scopedID, scoped := domain.WorkspaceScope(ctx); scoped && scopedID != workspaceID {
		return nil, infraerrors.Forbidden("VENDOR_CATALOG_SCOPE", "vendor catalog sync is limited to the default workspace")
	}
	ctx = domain.WithWorkspaceScope(domain.WithDefaultWorkspaceID(ctx, workspaceID), workspaceID)

	aggName := s.aggregateGroupName()
	spec, err := LoadDefaultVendorCatalogSpec()
	if err != nil {
		return nil, err
	}
	for _, v := range spec.Vendors {
		if strings.EqualFold(v.Slug, aggName) {
			return nil, errors.New("aggregate group must be distinct from vendor groups")
		}
	}
	res := &VendorCatalogSyncResult{DryRun: opts.DryRun, AggregateGroup: aggName}
	registry, labs, v2Registry, fetchErr := s.fetchRegistrySnapshot(ctx, opts.ForceRefresh)
	if fetchErr != nil {
		if len(registry) == 0 || !opts.DryRun {
			res.Skipped, res.SkipReason = true, fetchErr.Error()
			return res, nil
		}
		res.Warnings = append(res.Warnings, "Showing the last available registry snapshot: "+fetchErr.Error())
	}

	var tx *dbent.Tx
	if !opts.DryRun {
		tx, err = s.entClient.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err != nil {
			return nil, err
		}
		defer func() { _ = tx.Rollback() }()
		ctx = dbent.NewTxContext(ctx, tx)
		if err := lockVendorSync(ctx, tx); err != nil {
			return nil, err
		}
	}

	existingGroups, err := s.listVendorSyncGroups(ctx)
	if err != nil {
		return nil, err
	}
	groupByName := make(map[string]Group, len(existingGroups))
	for _, group := range existingGroups {
		key := strings.ToLower(strings.TrimSpace(group.Name))
		if prev, ok := groupByName[key]; !ok || (prev.Platform != PlatformComposite && group.Platform == PlatformComposite) {
			groupByName[key] = group
		}
	}
	aggGroup, exists := findExistingVendorGroup(VendorGroupPlan{Slug: aggName, IsAggregate: true}, existingGroups, groupByName)
	if !exists {
		if _, err := strconv.ParseInt(aggName, 10, 64); err == nil {
			return nil, fmt.Errorf("aggregate group ID %s does not exist in the default workspace", aggName)
		}
	} else {
		for _, v := range spec.Vendors {
			if strings.EqualFold(v.Slug, aggGroup.Name) {
				return nil, errors.New("aggregate group must be distinct from vendor groups")
			}
		}
	}
	managedNames := map[string]bool{strings.ToLower(aggGroup.Name): exists}
	for _, vendor := range spec.Vendors {
		managedNames[vendor.Slug] = true
	}

	accounts, err := s.listVendorSyncAccounts(ctx)
	if err != nil {
		return nil, err
	}
	aggChannel, err := s.vendorSyncChannel(ctx, aggGroup.ID)
	if err != nil {
		return nil, err
	}

	eligibleGroups := make(map[int64]bool)
	existingRoutes := make(map[int64][]CompositeModelRoute)
	for _, group := range existingGroups {
		// An account deliberately confined to an exclusive group must not be
		// published through the shared vendor pool.
		if !group.IsExclusive {
			eligibleGroups[group.ID] = true
		}
		if !managedNames[strings.ToLower(strings.TrimSpace(group.Name))] || group.Platform != PlatformComposite {
			continue
		}
		routes, err := s.compositeRouteRepo.ListByGroup(ctx, group.ID, true)
		if err != nil {
			return nil, fmt.Errorf("list composite routes for group %d: %w", group.ID, err)
		}
		existingRoutes[group.ID] = routes
	}
	groupsWithKeyRules, err := s.groupsWithModelKeyRules(ctx, existingRoutes)
	if err != nil {
		return nil, fmt.Errorf("check model restrictions before merging legacy routes: %w", err)
	}
	accounts = slices.DeleteFunc(accounts, func(account Account) bool {
		return len(account.GroupIDs) > 0 && !slices.ContainsFunc(account.GroupIDs, func(id int64) bool { return eligibleGroups[id] })
	})
	if err := s.syncFreeSelections(ctx, accounts, res); err != nil {
		return nil, fmt.Errorf("reconcile verified free selections: %w", err)
	}
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{
		Spec: spec, Registry: registry, Labs: labs, V2Registry: v2Registry, AggregateGroupName: aggName, Accounts: accounts, RelayFirst: true,
		ExistingGroups: existingGroups, ExistingRoutes: existingRoutes, AggregateChannel: aggChannel,
		GroupsWithKeyRules: groupsWithKeyRules,
	})
	res.Groups = plan.GroupDiffs
	res.Warnings = append(res.Warnings, plan.Warnings...)
	for _, group := range res.Groups {
		if group.CreateGroup {
			res.GroupsCreated++
		} else if group.UpdateGroup {
			res.GroupsUpdated++
		}
		res.RoutesAdded += group.RoutesAdded
		res.RoutesUpdated += group.RoutesUpdated
		res.RoutesRemoved += group.RoutesRemoved
	}

	managedIDs := make(map[string]int64, len(plan.VendorGroups))
	aggID := aggGroup.ID
	groups := append(slices.Clone(plan.VendorGroups), plan.AggregateGroup)
	for i, group := range groups {
		if len(group.Routes) == 0 {
			continue
		}
		diff := &res.Groups[i]
		id := diff.GroupID
		if opts.DryRun && id == 0 {
			// Synthetic identifiers let the preview include bindings to new groups.
			id = previewGroupIDBase + int64(i)
		}
		if !opts.DryRun {
			id, err = s.applyVendorGroup(ctx, group, *diff, plan.routeOps[i])
			if err != nil {
				return nil, fmt.Errorf("apply vendor group %q: %w", group.Slug, err)
			}
			diff.GroupID = id
		}
		if group.IsAggregate {
			aggID = id
		} else {
			managedIDs[group.Slug] = id
		}
	}

	platformPlans := planVendorPlatformGroups(accounts, existingGroups, managedNames)
	platformGroupIDs := make(map[string]int64, len(platformPlans))
	platformGroupNames := make(map[int64]string, len(platformPlans))
	for i, pp := range platformPlans {
		id := pp.ExistingGroupID
		if pp.CreateGroup {
			res.GroupsCreated++
			if opts.DryRun {
				id = previewGroupIDBase + 10000 + int64(i)
			} else {
				created, err := s.adminSvc.CreateGroup(ctx, &CreateGroupInput{
					Name:                  pp.Name,
					Description:           pp.Description,
					Platform:              pp.Platform,
					RateMultiplier:        1,
					SubscriptionType:      SubscriptionTypeStandard,
					AllowMessagesDispatch: pp.AllowMessagesDispatch,
					AllowImageGeneration:  pp.AllowImageGeneration,
					ModelAllowlist:        GroupModelAllowlist{Enabled: false},
				})
				if err != nil {
					return nil, fmt.Errorf("create platform group %q (%s): %w", pp.Name, pp.Platform, err)
				}
				id = created.ID
			}
		}
		res.PlatformGroups = append(res.PlatformGroups, VendorPlatformGroupDiff{
			Platform:    pp.Platform,
			Name:        pp.Name,
			GroupID:     id,
			CreateGroup: pp.CreateGroup,
		})
		if id > 0 {
			platformGroupIDs[pp.Platform] = id
			platformGroupNames[id] = pp.Name
			if _, exists := managedIDs[pp.Name]; !exists {
				managedIDs[pp.Name] = id
			}
		}
	}

	res.AccountBindingChanges = planAccountGroupBindings(accounts, plan.VendorGroups, managedIDs, aggID, aggName)
	res.AccountBindingChanges = mergePlatformAccountBindings(accounts, res.AccountBindingChanges, platformGroupIDs, platformGroupNames)
	res.AccountBindingsCount = len(res.AccountBindingChanges)
	if aggChannel != nil && aggID > 0 {
		if err := s.applyVendorChannel(ctx, aggChannel, aggID, managedIDs, plan.PricingAdditions, res); err != nil {
			return nil, err
		}
	}
	if opts.DryRun {
		return res, nil
	}
	for _, change := range res.AccountBindingChanges {
		if _, err := s.adminSvc.UpdateAccount(ctx, change.AccountID, &UpdateAccountInput{GroupIDs: &change.DesiredIDs, SkipMixedChannelCheck: true}); err != nil {
			return nil, fmt.Errorf("bind vendor groups for account %d: %w", change.AccountID, err)
		}
	}
	// Include this transaction's own generation increments without absorbing
	// an account refresh committed concurrently after the planning snapshot.
	if generation, tracked, readErr := modelCatalogGeneration(ctx, s.accountRepo, "catalog"); tracked && readErr == nil {
		res.committedGeneration = &generation
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit vendor catalog: %w", err)
	}
	InvalidateModelCatalogCaches()
	if s.channelSvc != nil && (len(res.ChannelGroupsBound) > 0 || res.PricingRowsAdded > 0) {
		s.channelSvc.InvalidateCache()
		var newGroupIDs []int64
		for _, name := range res.ChannelGroupsBound {
			newGroupIDs = append(newGroupIDs, managedIDs[name])
		}
		s.channelSvc.invalidateAuthCacheForGroups(dbent.NewTxContext(ctx, nil), nil, newGroupIDs)
	}
	return res, nil
}

// A legacy exact name can be the only spelling granted to a key. Alias
// resolution also requires the canonical grant, so keep those routes separate.
func (s *VendorCatalogSyncService) groupsWithModelKeyRules(ctx context.Context, routes map[int64][]CompositeModelRoute) (map[int64]bool, error) {
	var groupIDs []int64
	for id, groupRoutes := range routes {
		if slices.ContainsFunc(groupRoutes, func(route CompositeModelRoute) bool {
			return route.MatchType == CompositeRouteMatchExact && route.Endpoint == CompositeRouteEndpointAny && route.Notes == ""
		}) {
			groupIDs = append(groupIDs, id)
		}
	}
	if len(groupIDs) == 0 {
		return nil, nil
	}
	client := s.entClient
	if tx := dbent.TxFromContext(ctx); tx != nil {
		client = tx.Client()
	}
	rows, err := client.QueryContext(ctx, `SELECT DISTINCT k.group_id
		FROM api_keys k
		WHERE k.workspace_id = $1 AND k.deleted_at IS NULL AND k.group_id = ANY($2)
		  AND (EXISTS (SELECT 1 FROM model_access_rules r WHERE r.api_key_id = k.id AND r.workspace_id = k.workspace_id)
		    OR EXISTS (SELECT 1 FROM project_key_policies p WHERE p.api_key_id = k.id AND p.workspace_id = k.workspace_id AND p.model_mode = 'allow_list'))`,
		domain.ResourceWorkspaceID(ctx), pq.Array(groupIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	restricted := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		restricted[id] = true
	}
	return restricted, rows.Err()
}

func lockVendorSync(ctx context.Context, tx *dbent.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('vendor_catalog_sync', 0))")
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return errors.New("vendor catalog advisory lock returned no result")
	}
	var locked bool
	if err := rows.Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ErrVendorCatalogSyncConflict
	}
	return nil
}

func (s *VendorCatalogSyncService) listVendorSyncGroups(ctx context.Context) ([]Group, error) {
	var groups []Group
	for page := 1; ; page++ {
		p := pagination.PaginationParams{Page: page, PageSize: 1000, SortBy: "id", SortOrder: "asc"}
		batch, _, err := s.groupRepo.ListWithFilters(ctx, p, "", "", "", nil)
		if err != nil {
			return nil, fmt.Errorf("list vendor sync groups: %w", err)
		}
		groups = append(groups, batch...)
		if len(batch) < p.Limit() {
			return groups, nil
		}
	}
}

func (s *VendorCatalogSyncService) listVendorSyncAccounts(ctx context.Context) ([]Account, error) {
	var accounts []Account
	for page := 1; ; page++ {
		p := pagination.PaginationParams{Page: page, PageSize: 1000, SortBy: "id", SortOrder: "asc"}
		batch, pageInfo, err := s.accountRepo.ListWithFilters(ctx, p, "", "", "", "", 0, "")
		if err != nil {
			return nil, fmt.Errorf("list vendor sync accounts: %w", err)
		}
		accounts = append(accounts, batch...)
		if pageInfo == nil || int64(p.Offset()+p.Limit()) >= pageInfo.Total {
			return accounts, nil
		}
	}
}

func (s *VendorCatalogSyncService) vendorSyncChannel(ctx context.Context, aggregateID int64) (*Channel, error) {
	if aggregateID <= 0 {
		return nil, nil
	}
	store, ok := s.channelRepo.(vendorCatalogChannelWriter)
	if !ok {
		return nil, errors.New("vendor catalog channel store is unavailable")
	}
	return store.ReadVendorCatalogChannel(ctx, aggregateID)
}

func (s *VendorCatalogSyncService) applyVendorGroup(ctx context.Context, group VendorGroupPlan, diff VendorGroupDiff, ops vendorSyncRouteOp) (int64, error) {
	id := diff.GroupID
	switch {
	case diff.CreateGroup:
		created, err := s.adminSvc.CreateGroup(ctx, &CreateGroupInput{
			Name: group.Slug, Description: group.Description, Platform: PlatformComposite,
			RateMultiplier: 1, SubscriptionType: SubscriptionTypeStandard,
			AllowMessagesDispatch: group.AllowMessagesDispatch, ModelAllowlist: group.Allowlist,
		})
		if err != nil {
			return 0, err
		}
		id = created.ID
	case diff.UpdateGroup:
		input := UpdateGroupInput{Platform: PlatformComposite, ModelAllowlist: &group.Allowlist}
		if group.AllowMessagesDispatch {
			input.AllowMessagesDispatch = &group.AllowMessagesDispatch
		}
		if _, err := s.adminSvc.UpdateGroup(ctx, id, &input); err != nil {
			return 0, err
		}
	}
	for _, obsolete := range ops.remove {
		if err := s.compositeRouteRepo.Delete(ctx, obsolete.ID); err != nil {
			return 0, err
		}
	}
	// Free obsolete alias names before reassigning them within the transaction.
	for _, update := range ops.update {
		if len(update.current.Aliases) > 0 && !slices.Equal(update.current.Aliases, update.input.Aliases) {
			old := update.current
			old.Aliases = nil
			if err := s.compositeRouteRepo.Update(ctx, &old); err != nil {
				return 0, err
			}
		}
	}
	for _, update := range ops.update {
		route, err := compositeRouteFromInput(id, update.input)
		if err != nil {
			return 0, err
		}
		route.ID = update.current.ID
		if err := s.compositeRouteRepo.Update(ctx, route); err != nil {
			return 0, fmt.Errorf("update %q: %w", route.PublicModel, err)
		}
	}
	for _, input := range ops.create {
		route, err := compositeRouteFromInput(id, input)
		if err != nil {
			return 0, err
		}
		if err := s.compositeRouteRepo.Create(ctx, route); err != nil {
			return 0, fmt.Errorf("create %q: %w", route.PublicModel, err)
		}
	}
	return id, nil
}

func (s *VendorCatalogSyncService) applyVendorChannel(ctx context.Context, ch *Channel, aggregateID int64, managed map[string]int64, pricing []VendorPricingCandidate, res *VendorCatalogSyncResult) error {
	nameByID := make(map[int64]string, len(managed))
	var ids []int64
	for name, id := range managed {
		if !slices.Contains(ch.GroupIDs, id) {
			nameByID[id] = name
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if res.DryRun {
		realIDs := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return id >= previewGroupIDBase })
		conflicts, err := s.channelRepo.GetGroupsInOtherChannels(ctx, ch.ID, realIDs)
		if err != nil {
			return err
		}
		ids = slices.DeleteFunc(ids, func(id int64) bool { return slices.Contains(conflicts, id) })
		res.PricingRowsAdded = len(pricing)
	} else if len(ids) > 0 || len(pricing) > 0 {
		writer, ok := s.channelRepo.(vendorCatalogChannelWriter)
		if !ok {
			return errors.New("vendor catalog channel writer is unavailable")
		}
		var err error
		ids, res.PricingRowsAdded, err = writer.AppendVendorCatalogChannel(ctx, ch.ID, aggregateID, ids, pricing)
		if err != nil {
			return err
		}
	}
	for _, id := range ids {
		res.ChannelGroupsBound = append(res.ChannelGroupsBound, nameByID[id])
	}
	slices.Sort(res.ChannelGroupsBound)
	return nil
}

func (s *VendorCatalogSyncService) MaybeRunScheduled(ctx context.Context, now time.Time, interval time.Duration) {
	if s == nil || s.cfg == nil || !s.cfg.Gateway.VendorCatalogSyncEnabled || s.cfg.RunMode == config.RunModeSimple {
		return
	}
	if interval <= 0 {
		interval = defaultModelCatalogRefreshInterval
	}
	// Account creation, manual applies and automatic discovery advance the
	// catalog generation. Reconcile those changes using cached provider data
	// without waiting an entire provider refresh interval.
	generation, tracked, readErr := modelCatalogGeneration(ctx, s.accountRepo, "catalog")
	s.mu.Lock()
	due := !now.Before(s.nextRunAt)
	changed := readErr == nil && tracked && generation != s.lastGeneration
	if s.running || now.Before(s.retryingAt) || (!due && !changed) {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.retryingAt = now.Add(min(interval, 5*time.Minute))
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	res, err := s.Sync(ctx, VendorCatalogSyncOptions{ForceRefresh: due})
	if err != nil {
		if !errors.Is(err, ErrVendorCatalogSyncConflict) {
			logger.LegacyPrintf("service.vendor_catalog_sync", "scheduled sync failed: %v", err)
		}
		return
	}
	if res.Skipped {
		logger.LegacyPrintf("service.vendor_catalog_sync", "scheduled sync skipped: %s", res.SkipReason)
		return
	}
	s.mu.Lock()
	if due {
		s.nextRunAt = now.Add(interval)
	}
	if res.committedGeneration != nil {
		generation = *res.committedGeneration
	}
	s.lastGeneration = generation
	s.retryingAt = time.Time{}
	s.mu.Unlock()
	logger.LegacyPrintf("service.vendor_catalog_sync", "scheduled sync completed: groups_created=%d routes_added=%d routes_updated=%d routes_removed=%d", res.GroupsCreated, res.RoutesAdded, res.RoutesUpdated, res.RoutesRemoved)
}

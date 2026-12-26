package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	vendorcatalog "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/resources/vendor-catalog"
)

// VendorCatalogSpec defines the embedded first-party vendor table and routing
// priorities used to build official vendor composite groups.
type VendorCatalogSpec struct {
	RelayPriority     []string             `json:"relay_priority"`
	RelayEquivalences map[string]string    `json:"relay_equivalences"`
	Vendors           []VendorCatalogEntry `json:"vendors"`
}

// VendorCatalogEntry describes one first-party model vendor.
type VendorCatalogEntry struct {
	Slug                  string   `json:"slug"`
	DisplayName           string   `json:"display_name"`
	ModelsDevProviders    []string `json:"models_dev_providers"`
	ModelsDevLabs         []string `json:"models_dev_labs,omitempty"`
	OpenRouterPublishers  []string `json:"openrouter_publishers"`
	NativePlatform        string   `json:"native_platform"`
	OpenRouterPrefix      string   `json:"openrouter_prefix"`
	AllowMessagesDispatch bool     `json:"allow_messages_dispatch,omitempty"`
	Supplement            []string `json:"supplement,omitempty"`
}

// vendorModelsDevProvider is the minimal subset of https://models.dev/api.json
// needed by vendor catalog sync (including status and USD/1M token pricing).
type vendorModelsDevProvider struct {
	ID     string                          `json:"id"`
	Name   string                          `json:"name"`
	Models map[string]vendorModelsDevModel `json:"models"`
}

type vendorModelsDevModel struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Status     string               `json:"status"`
	Cost       *vendorModelsDevCost `json:"cost"`
	Modalities modelsDevModalities  `json:"modalities"`
}

type vendorModelsDevCost struct {
	Input      *float64 `json:"input"`
	Output     *float64 `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

// vendorModelsDevV2Provider is the minimal subset of models.dev's v2 API
// (?type=embedding,image,video,transcription,speech) covering non-chat models
// omitted by api.json (v1).
type vendorModelsDevV2Provider struct {
	ID     string                            `json:"id"`
	Name   string                            `json:"name"`
	Models map[string]vendorModelsDevV2Model `json:"models"`
}

type vendorModelsDevV2Model struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	Type       string              `json:"type"`
	Status     string              `json:"status"`
	Modalities modelsDevModalities `json:"modalities"`
}

// acceptedVendorTargetPlatforms mirrors composite_model_routes_target_platform_check
// so an invalid or unmigrated native platform in vendors.json is dropped with a
// warning instead of aborting the sync.
var acceptedVendorTargetPlatforms = map[string]struct{}{
	"anthropic": {}, "openai": {}, "gemini": {}, "antigravity": {}, "grok": {},
	"kimi": {}, "zhipu": {}, "deepseek": {}, "minimax": {}, "opencode_go": {},
	"cursor": {}, "qianwen": {}, "commandcode": {}, "qianfan": {}, "hunyuan": {},
	"mistral": {}, "openrouter": {}, "bedrock": {}, "volcengine": {},
	"bailing": {}, "byteplus": {}, "longcat": {}, "mimo": {}, "mimo_token_cn": {},
	"mimo_token_sg": {}, "mimo_token_eu": {}, "nvidia": {}, "qwencloud": {},
	"qwencloud_maas_token": {}, "qwencloud_token": {}, "stepfun_api": {},
	"stepfun_api_intl": {}, "stepfun_plan": {}, "stepfun_plan_intl": {},
	"workbuddy": {}, "kilo": {},
	"a6api": {}, "aicodemirror": {}, "aicodewith": {}, "aicoding": {}, "aigocode": {},
	"aihubmix": {}, "amux": {}, "apikey_fun": {}, "apinebula": {}, "astron_coding": {},
	"atlascloud": {}, "azure_openai": {}, "ccsub": {}, "cherryin": {}, "claudeapi": {},
	"claudecn": {}, "code0": {}, "code_9527": {}, "compshare": {}, "compshare_coding": {},
	"crazyrouter": {}, "crazyrouter_intl": {}, "cubence": {}, "dmxapi": {}, "dmxapi_com": {},
	"dmxapi_ssvip": {}, "eflowcode": {}, "fennoai": {}, "fluxa": {}, "jiekou": {},
	"kat_coder": {}, "micu": {}, "modelscope": {}, "novita": {}, "packycode": {},
	"pateway": {}, "pipellm": {}, "ppio": {}, "qiniu": {}, "relaxycode": {},
	"rightcode": {}, "runapi": {}, "shengsuanyun": {}, "siliconflow_cn": {}, "siliconflow_global": {},
	"soleapi": {}, "soshow": {}, "sssaicode": {}, "subrouter": {}, "sudocode_chat": {},
	"sudocode_us": {}, "teamorouter": {}, "teamorouter_com": {}, "therouter": {}, "together": {},
	"xycai": {}, "zetaapi": {}, "github_copilot": {}, "nous_research": {}, "astron_token": {}, "kaggle": {},
}

// LoadDefaultVendorCatalogSpec decodes the embedded vendors.json specification.
func LoadDefaultVendorCatalogSpec() (VendorCatalogSpec, error) {
	var spec VendorCatalogSpec
	if err := json.Unmarshal(vendorcatalog.VendorsJSON(), &spec); err != nil {
		return VendorCatalogSpec{}, fmt.Errorf("decode embedded vendor catalog spec: %w", err)
	}
	return spec, nil
}

func isAcceptedVendorTargetPlatform(platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" || !domain.IsConcretePlatform(p) {
		return false
	}
	_, ok := acceptedVendorTargetPlatforms[p]
	return ok
}

const vendorCatalogManagedRoute = "Managed by vendor catalog sync"

func managedVendorRoute(notes string) bool {
	return notes == vendorCatalogManagedRoute || strings.HasPrefix(notes, vendorCatalogManagedRoute+": ")
}

func vendorCatalogTask(kind string) string {
	switch kind {
	case "image", "video", "speech", "transcription", "embedding", "rerank", "decision":
		return kind
	default:
		return ""
	}
}

type vendorOfficialModel struct {
	inventoryOnly  bool
	task           string
	canonical      string
	familyKey      string
	dedupKey       string
	nativeUpstream string
	openRouterID   string
	fromFP         bool
	variantAliases []string
	nativeCost     *vendorModelsDevCost
	openRouterCost *vendorModelsDevCost
}

// VendorGroupPlan describes the desired state for one managed composite group.
type VendorGroupPlan struct {
	Slug                  string
	DisplayName           string
	Description           string
	NativePlatform        string
	AllowMessagesDispatch bool
	IsAggregate           bool
	Routes                []CompositeRouteInput
	Allowlist             GroupModelAllowlist
	TargetPlatforms       map[string]struct{}
	PricingCandidates     []VendorPricingCandidate
}

// VendorPricingCandidate represents an official per-token price derived from
// models.dev cost (USD per 1M tokens -> USD per token) for missing-only backfill.
type VendorPricingCandidate struct {
	Platform        string
	Model           string
	InputPrice      *float64
	OutputPrice     *float64
	CacheReadPrice  *float64
	CacheWritePrice *float64
}

// VendorGroupDiff summarizes planned/applied route and group changes for one group.
type VendorGroupDiff struct {
	Name          string   `json:"name"`
	GroupID       int64    `json:"group_id,omitempty"`
	IsAggregate   bool     `json:"is_aggregate,omitempty"`
	CreateGroup   bool     `json:"create_group"`
	UpdateGroup   bool     `json:"update_group"`
	TotalRoutes   int      `json:"total_routes"`
	RoutesAdded   int      `json:"routes_added"`
	RoutesUpdated int      `json:"routes_updated"`
	RoutesRemoved int      `json:"routes_removed"`
	AddedModels   []string `json:"added_models,omitempty"`
	UpdatedModels []string `json:"updated_models,omitempty"`
	RemovedModels []string `json:"removed_models,omitempty"`
}

// VendorAccountBindingChange describes a planned/applied group binding change on one account.
type VendorAccountBindingChange struct {
	AccountID   int64    `json:"account_id"`
	AccountName string   `json:"account_name"`
	Platform    string   `json:"platform"`
	AddedGroups []string `json:"added_groups,omitempty"`
	DesiredIDs  []int64  `json:"-"`
}

// VendorCatalogSyncPlan is the complete pure diff produced by BuildVendorCatalogSyncPlan.
type VendorCatalogSyncPlan struct {
	AggregateGroupName string
	VendorGroups       []VendorGroupPlan
	AggregateGroup     VendorGroupPlan
	GroupDiffs         []VendorGroupDiff
	PricingAdditions   []VendorPricingCandidate
	Warnings           []string
	routeOps           []vendorSyncRouteOp
}

type vendorSyncRouteOp struct {
	create []CompositeRouteInput
	update []struct {
		current CompositeModelRoute
		input   CompositeRouteInput
	}
	remove []CompositeModelRoute
}

type vendorCatalogPlanInput struct {
	RelayFirst         bool
	Spec               VendorCatalogSpec
	Registry           map[string]vendorModelsDevProvider
	Labs               map[string]vendorModelsDevModel
	V2Registry         map[string]vendorModelsDevV2Provider
	AggregateGroupName string
	Accounts           []Account
	ExistingGroups     []Group
	ExistingRoutes     map[int64][]CompositeModelRoute
	GroupsWithKeyRules map[int64]bool
	AggregateChannel   *Channel
}

// Each model can be served under several distinct wire names on one platform.
// Never discard a working account just because another has a shorter spelling.
type servedRelayIndex map[string]map[string][]string

func shouldSkipAccountRelayModel(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" || strings.ContainsAny(lower, "*? \r\n\t") || strings.HasPrefix(lower, "~") || strings.HasPrefix(lower, "tab_") {
		return true
	}
	if strings.HasSuffix(lower, "-disabled") {
		return true
	}
	switch lower {
	case "auto", "default", "fast-model", "balanced-model", "deep-model", "max-model", "openrouter/free", "kilo-auto/free":
		return true
	}
	return false
}

// Catalog identity uses only explicit equivalences. Dated releases, preview,
// speed, context and pricing variants must not be silently substituted.
func canonicalCatalogDedupKey(model, vendorSlug string, equivalences map[string]string) string {
	key := domain.PublicVendorModelKey(model, vendorSlug)
	if equivalent := equivalences[key]; equivalent != "" {
		key = equivalent
	}
	return compositeFamilyKey(key)
}

func preferCanonicalModelName(candidate, existing string, candFromFP, existingFromFP bool) bool {
	if candFromFP != existingFromFP {
		return candFromFP
	}
	if len(candidate) != len(existing) {
		return len(candidate) < len(existing)
	}
	return candidate < existing
}

// routingInventory is used only to plan configuration, never to authorize a
// request. A failed credential check must not erase the last successful model
// list for the same identity. Explicit exclusions and private mappings still win.
func routingInventory(account *Account) *AccountModelCatalogSnapshot {
	if account.ModelSelectionDeniesAll() {
		return nil
	}
	if account.ModelCatalogState().Result != "credentials_invalid" {
		return account.EffectiveUpstreamModelCatalogForCredentialAccount(account.modelCatalogCredentialAccount)
	}
	saved := account.GetUpstreamModelCatalog()
	if saved == nil || saved.SourceKind != "live" || !modelCatalogIdentityMatches(account, account.modelCatalogCredentialAccount, saved) {
		return nil
	}
	var scope AccountModelAllowlist
	decodeCatalogExtra(account.Extra, UpstreamModelAllowlistExtraKey, &scope)
	if scope.Enabled && !legacyUpgradeFreeze(scope) {
		saved.EligibleModels = slices.DeleteFunc(slices.Clone(saved.EligibleModels), func(m AccountCatalogModel) bool {
			return !slices.Contains(scope.Models, m.ID)
		})
	}
	return saved
}

// mediaTargets requires both a credential-scoped model listing and a bound
// adapter. A platform catalog entry alone never enables an inference route.
func mediaTargets(accounts []Account, equivalences map[string]string) map[string]map[string]string {
	byTask := map[string]map[string]string{}
	for i := range accounts {
		account := &accounts[i]
		if account.IsShadow() || !isAcceptedVendorTargetPlatform(account.Platform) {
			continue
		}
		snapshot := account.GetUpstreamModelCatalog()
		if snapshot == nil || !snapshot.Complete || snapshot.SourceKind != "live" || !modelCatalogIdentityMatches(account, account.modelCatalogCredentialAccount, snapshot) {
			continue
		}
		for _, id := range hostedMediaCandidates(account) {
			if !selectedHostedMedia(account, id) || internalMappedTarget(account, id) {
				continue
			}
			vendor := domain.PublicModelVendor(id, account.Platform)
			key := generationTask(id) + "\x00" + vendor + "\x00" + canonicalCatalogDedupKey(id, vendor, equivalences)
			if byTask[key] == nil {
				byTask[key] = map[string]string{}
			}
			byTask[key][account.Platform] = id
		}
		for _, model := range snapshot.EligibleModels {
			if shouldSkipAccountRelayModel(model.ID) || internalMappedTarget(account, model.ID) || !slices.Contains(snapshot.DiscoveredModels, model.ID) {
				continue
			}
			if scope := account.restrictedPublicModels(); scope != nil && !scope.allowsWireModel(account, model.ID) {
				continue
			}
			base := verifiedLaneBase(account, model.ID, true)
			vendor := domain.PublicModelVendor(base, account.Platform)
			key := vendor + "\x00" + canonicalCatalogDedupKey(base, vendor, equivalences)
			for _, endpoint := range model.Endpoints {
				var tasks []string
				switch endpoint {
				case "images", "grok_media_generation":
					tasks = []string{"image", "video"}
				case "speech":
					tasks = []string{"speech"}
				case "transcriptions":
					tasks = []string{"transcription"}
				case "embeddings":
					tasks = []string{"embedding"}
				case "rerank":
					tasks = []string{"rerank"}
				}
				for _, task := range tasks {
					action := map[string]string{"image": "image.generate", "video": "video.generate", "speech": "audio.tts", "transcription": "audio.stt", "embedding": "embeddings", "rerank": "rerank"}[task]
					if !platformActionAdapterBound(account, action) {
						continue
					}
					index := task + "\x00" + key
					if byTask[index] == nil {
						byTask[index] = map[string]string{}
					}
					old := byTask[index][account.Platform]
					if old == "" || preferRelaySpelling(model.ID, old) {
						byTask[index][account.Platform] = model.ID
					}
				}
			}
		}
	}
	return byTask
}

// verifiedLaneBase removes a transport-specific tariff suffix for internal
// matching only. Keep the original wire ID for authorization and billing.
func verifiedLaneBase(account *Account, model string, eligible bool) string {
	if !eligible {
		return model
	}
	if account.ModelCatalogState().Result == "credentials_invalid" {
		// Preserve a verified free spelling as configuration only. At dispatch
		// the account must pass current identity, health and tariff checks again.
		meta, ok := account.GetUpstreamModelMetadata(model)
		if !ok || meta.Free == nil || !*meta.Free {
			return model
		}
		if account.IsOpenRouterFreeModel(model) || account.IsKiloFree() {
			return strings.TrimSuffix(model, ":free")
		}
		if account.IsOpenCodeZenFree() {
			return strings.TrimSuffix(model, "-free")
		}
		return model
	}
	switch {
	case account.IsOpenRouterFreeModel(model) && verifiedOpenRouterFreeTariff(account, model):
		return strings.TrimSuffix(model, ":free")
	case account.IsKiloFree() && verifiedKiloFreeTariff(account, model):
		return strings.TrimSuffix(strings.TrimSuffix(model, ":free"), "-free")
	case account.IsOpenCodeZenFree() && strings.HasSuffix(model, "-free") && zenFreeModelAllowed(account, model):
		return strings.TrimSuffix(model, "-free")
	}
	return model
}

func observedRelayName(platform, spelling string) string {
	switch platform {
	case PlatformWorkBuddy:
		switch spelling {
		case "deepseek-v4.1-flash-sg":
			return "deepseek-v4.1-flash"
		case "hy4flash-free":
			return "hy4-flash"
		}
	case PlatformCommandCode:
		if strings.HasPrefix(spelling, "recursive/flint-") || strings.HasPrefix(spelling, "reflection/beam-") {
			return strings.TrimSuffix(spelling, ":free")
		}
	}
	return spelling
}

func buildServedRelayIndex(accounts []Account, equivalences map[string]string) servedRelayIndex {
	idx := servedRelayIndex{}
	for i := range accounts {
		acc := &accounts[i]
		if acc.IsShadow() || !isAcceptedVendorTargetPlatform(acc.Platform) || acc.ModelSelectionDeniesAll() {
			continue
		}
		var names []string
		if acc.restrictedPublicModels() != nil || len(configuredModelMapping(acc)) > 0 {
			names, _ = acc.ConfiguredPublicModelNames()
		}
		eligible := make(map[string]bool)
		snapshot := routingInventory(acc)
		if snapshot != nil {
			for _, member := range snapshot.EligibleModels {
				if internalMappedTarget(acc, member.ID) {
					continue
				}
				names = append(names, member.ID)
				if snapshot.Complete && snapshot.SourceKind == "live" && slices.Contains(snapshot.DiscoveredModels, member.ID) &&
					(slices.Contains(member.Endpoints, CompositeRouteEndpointChatCompletions) || slices.Contains(member.Endpoints, CompositeRouteEndpointMessages) || slices.Contains(member.Endpoints, CompositeRouteEndpointResponses)) {
					eligible[member.ID] = true
				}
			}
		}
		if acc.Platform == PlatformAntigravity {
			// Antigravity only advertises the wire IDs proven by the account's
			// current live catalog. Bare public aliases resolve to the served
			// tiered ID instead of being forwarded verbatim.
			live := antigravityLiveRelayCatalog(snapshot)
			names = append(names, antigravityRelayMappingNames(acc)...)
			for _, spelling := range names {
				if shouldSkipAccountRelayModel(spelling) {
					continue
				}
				upstream, ok := antigravityLiveRelayUpstream(acc, spelling, live)
				if !ok {
					continue
				}
				base := verifiedLaneBase(acc, spelling, eligible[spelling])
				if eligible[spelling] {
					base = observedRelayName(acc.Platform, base)
				}
				vendor := domain.PublicModelVendor(base, acc.Platform)
				if equivalent := equivalences[strings.ToLower(base)]; equivalent != "" {
					vendor = domain.PublicModelVendor(equivalent, acc.Platform)
				}
				key := vendor + "\x00" + canonicalCatalogDedupKey(base, vendor, equivalences)
				if idx[key] == nil {
					idx[key] = make(map[string][]string)
				}
				serviceNames := idx[key][acc.Platform]
				if !slices.Contains(serviceNames, upstream) {
					idx[key][acc.Platform] = append(serviceNames, upstream)
				}
			}
			continue
		}
		for _, spelling := range names {
			if shouldSkipAccountRelayModel(spelling) {
				continue
			}
			base := verifiedLaneBase(acc, spelling, eligible[spelling])
			// Provider-specific spellings identify the same published model. This
			// never grants the zero tariff or changes the outbound billing ID.
			if eligible[spelling] {
				base = observedRelayName(acc.Platform, base)
			}
			vendor := domain.PublicModelVendor(base, acc.Platform)
			if equivalent := equivalences[strings.ToLower(base)]; equivalent != "" {
				vendor = domain.PublicModelVendor(equivalent, acc.Platform)
			}
			key := vendor + "\x00" + canonicalCatalogDedupKey(base, vendor, equivalences)
			if idx[key] == nil {
				idx[key] = make(map[string][]string)
			}
			relayNames := idx[key][acc.Platform]
			if !slices.Contains(relayNames, spelling) {
				idx[key][acc.Platform] = append(relayNames, spelling)
			}
		}
	}
	return idx
}

// antigravityLiveRelayCatalog returns the wire IDs proven by the account's
// current complete live catalog. Only these IDs may back an Antigravity target.
func antigravityLiveRelayCatalog(snapshot *AccountModelCatalogSnapshot) map[string]bool {
	live := make(map[string]bool)
	if snapshot == nil || !snapshot.Complete || snapshot.SourceKind != "live" {
		return live
	}
	discovered := make(map[string]struct{}, len(snapshot.DiscoveredModels))
	for _, id := range snapshot.DiscoveredModels {
		if id = strings.TrimSpace(id); id != "" {
			discovered[id] = struct{}{}
		}
	}
	for _, member := range snapshot.EligibleModels {
		id := strings.TrimSpace(member.ID)
		if _, ok := discovered[id]; !ok {
			continue
		}
		live[id] = true
	}
	return live
}

// antigravityRelayMappingNames lists the public names the account mapping can
// rewrite. The live catalog gate still decides which of them are served.
func antigravityRelayMappingNames(acc *Account) []string {
	mapping := acc.GetModelMapping()
	if len(mapping) == 0 {
		return nil
	}
	names := make([]string, 0, len(mapping))
	for name := range mapping {
		if shouldSkipAccountRelayModel(name) || internalMappedTarget(acc, name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// antigravityLiveRelayUpstream resolves the wire ID Antigravity will actually
// send for a public relay spelling. It admits a target only when that wire ID
// is present in the account's live catalog.
func antigravityLiveRelayUpstream(acc *Account, spelling string, live map[string]bool) (string, bool) {
	spelling = strings.TrimSpace(spelling)
	if acc == nil || spelling == "" || len(live) == 0 {
		return "", false
	}
	if live[spelling] {
		return spelling, true
	}
	// Bare Gemini families resolve to the served tiered wire ID when their
	// configured alias points at a retired tier (for example
	// gemini-3.8-flash -> gemini-3.8-flash-tiered).
	geminiVariant := func() (string, bool) {
		if !strings.HasPrefix(spelling, "gemini-") || hasGeminiThinkingVariantSuffix(spelling) {
			return "", false
		}
		for _, level := range []string{"high", "medium", "low", "tiered"} {
			if candidate := spelling + "-" + level; live[candidate] {
				return candidate, true
			}
		}
		return "", false
	}
	if selection := acc.restrictedPublicModels(); selection != nil {
		if target, ok := selection.resolve(spelling); ok && target != spelling {
			if live[target] {
				return target, true
			}
			if variant, ok := geminiVariant(); ok {
				return variant, true
			}
			return "", false
		}
	}
	rawMapping := configuredModelMapping(acc)
	if mapped, matched := resolveRequestedModelInMapping(rawMapping, spelling); matched {
		mapped = strings.TrimSpace(mapped)
		if mapped != "" && live[mapped] {
			return mapped, true
		}
		if variant, ok := geminiVariant(); ok {
			return variant, true
		}
		return "", false
	}
	if mapped, matched := resolveRequestedModelInMapping(acc.GetModelMapping(), spelling); matched && mapped != spelling {
		mapped = strings.TrimSpace(mapped)
		if mapped != "" && live[mapped] {
			return mapped, true
		}
		if variant, ok := geminiVariant(); ok {
			return variant, true
		}
		return "", false
	}
	return geminiVariant()
}

func preferRelaySpelling(candidate, existing string) bool {
	candSlash := strings.Contains(candidate, "/")
	existSlash := strings.Contains(existing, "/")
	if candSlash != existSlash {
		return !candSlash
	}
	if len(candidate) != len(existing) {
		return len(candidate) < len(existing)
	}
	return candidate < existing
}

func stripPublisherPrefixForVendor(rawID, vendorSlug string) (bare string, hadPrefix bool) {
	lower := strings.ToLower(strings.TrimSpace(rawID))
	lower = strings.TrimPrefix(lower, "models/")
	if slash := strings.IndexByte(lower, '/'); slash > 0 && slash < len(lower)-1 {
		rest := strings.TrimSpace(lower[slash+1:])
		if !strings.Contains(rest, "/") && domain.PublicModelVendor(rest, "") == vendorSlug {
			return rest, true
		}
	}
	return lower, false
}

func collectVendorOfficialModels(
	vendor VendorCatalogEntry,
	registry map[string]vendorModelsDevProvider,
	labs map[string]vendorModelsDevModel,
	v2Registry map[string]vendorModelsDevV2Provider,
	equivalences map[string]string,
) []vendorOfficialModel {
	byDedup := make(map[string]*vendorOfficialModel)
	order := make([]string, 0)

	upsert := func(canonical, nativeUpstream, openRouterID string, cost *vendorModelsDevCost, fromFP bool, variantAlias string) {
		canonical = strings.ToLower(strings.TrimSpace(canonical))
		if canonical == "" || strings.ContainsAny(canonical, "*? \r\n\t") || strings.HasPrefix(canonical, "~") {
			return
		}
		dkey := canonicalCatalogDedupKey(canonical, vendor.Slug, equivalences)
		if dkey == "" {
			dkey = compositeFamilyKey(canonical)
		}
		entry := byDedup[dkey]
		if entry == nil {
			entry = &vendorOfficialModel{
				canonical: canonical,
				familyKey: compositeFamilyKey(canonical),
				dedupKey:  dkey,
				fromFP:    fromFP,
			}
			byDedup[dkey] = entry
			order = append(order, dkey)
		} else if canonical != entry.canonical {
			if preferCanonicalModelName(canonical, entry.canonical, fromFP, entry.fromFP) {
				entry.variantAliases = append(entry.variantAliases, entry.canonical)
				entry.canonical = canonical
				entry.familyKey = compositeFamilyKey(canonical)
				if fromFP {
					entry.fromFP = true
				}
			} else {
				entry.variantAliases = append(entry.variantAliases, canonical)
			}
		}
		if fromFP {
			entry.fromFP = true
		}
		if variantAlias != "" {
			entry.variantAliases = append(entry.variantAliases, variantAlias)
		}
		if fromFP && nativeUpstream != "" {
			if entry.nativeUpstream == "" {
				entry.nativeUpstream, entry.nativeCost = nativeUpstream, cost
			}
		}
		if openRouterID != "" {
			if entry.openRouterID == "" {
				entry.openRouterID, entry.openRouterCost = openRouterID, cost
			}
		}
	}

	// 1. First-party providers in models.dev (highest authority for API IDs & pricing).
	for _, providerKey := range vendor.ModelsDevProviders {
		prov, ok := registry[providerKey]
		if !ok || len(prov.Models) == 0 {
			continue
		}
		ids := make([]string, 0, len(prov.Models))
		for id := range prov.Models {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			m := prov.Models[id]
			if strings.EqualFold(strings.TrimSpace(m.Status), "deprecated") {
				continue
			}
			bare, hadPrefix := stripPublisherPrefixForVendor(id, vendor.Slug)
			if strings.Contains(bare, "/") || strings.Contains(bare, ":") || domain.PublicModelVendor(bare, "") != vendor.Slug {
				continue
			}
			nativeUp := strings.TrimSpace(id)
			variant := ""
			if hadPrefix {
				variant = nativeUp
			}
			upsert(bare, nativeUp, "", m.tokenCost(), true, variant)
		}
	}

	// 2. First-party lab catalog from models.dev/models.json (canonical official model roster).
	if len(labs) > 0 && vendor.Slug != "deepseek" {
		// Most lab IDs match the vendor slug. Only special names need an
		// explicit mapping. Keep DeepSeek limited to its current API roster.
		labSet := map[string]struct{}{vendor.Slug: {}}
		for _, lab := range vendor.ModelsDevLabs {
			labSet[strings.ToLower(strings.TrimSpace(lab))] = struct{}{}
		}
		ids := make([]string, 0)
		for fullID := range labs {
			lab, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(fullID)), "/")
			if !ok {
				continue
			}
			if _, match := labSet[lab]; match {
				ids = append(ids, fullID)
			}
		}
		sort.Strings(ids)
		for _, fullID := range ids {
			m := labs[fullID]
			if strings.EqualFold(strings.TrimSpace(m.Status), "deprecated") {
				continue
			}
			_, rest, ok := strings.Cut(strings.ToLower(strings.TrimSpace(fullID)), "/")
			if !ok || rest == "" || strings.Contains(rest, "/") || strings.Contains(rest, ":") || strings.HasPrefix(rest, "~") {
				continue
			}
			if domain.PublicModelVendor(rest, "") != vendor.Slug {
				continue
			}
			upsert(rest, "", "", m.tokenCost(), false, "")
		}
	}

	// 3. OpenRouter publisher models in models.dev for full OpenRouter-level breadth.
	if orProv, ok := registry[PlatformOpenRouter]; ok && len(vendor.OpenRouterPublishers) > 0 {
		pubSet := make(map[string]struct{}, len(vendor.OpenRouterPublishers))
		for _, pub := range vendor.OpenRouterPublishers {
			pubSet[strings.ToLower(strings.TrimSpace(pub))] = struct{}{}
		}
		ids := make([]string, 0, len(orProv.Models))
		for id := range orProv.Models {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, fullID := range ids {
			m := orProv.Models[fullID]
			if strings.EqualFold(strings.TrimSpace(m.Status), "deprecated") {
				continue
			}
			lowerFull := strings.ToLower(strings.TrimSpace(fullID))
			if strings.Contains(lowerFull, ":") {
				continue
			}
			pub, rest, ok := strings.Cut(lowerFull, "/")
			if !ok || rest == "" || strings.Contains(rest, "/") || strings.HasPrefix(rest, "~") {
				continue
			}
			if _, match := pubSet[pub]; !match {
				continue
			}
			// DeepSeek's first-party list is authoritative for currently supported
			// models. Preserve relay spellings only for those same model families.
			if vendor.Slug == "deepseek" && byDedup[canonicalCatalogDedupKey(rest, vendor.Slug, equivalences)] == nil {
				continue
			}
			canonical := rest
			if domain.PublicModelVendor(rest, "") != vendor.Slug {
				canonical = lowerFull
			}
			if domain.PublicModelVendor(canonical, "") != vendor.Slug {
				continue
			}
			upsert(canonical, "", fullID, m.tokenCost(), false, fullID)
		}
	}

	// 1b. First-party non-chat models (image, video, speech, transcription, embedding) from models.dev v2.
	for _, providerKey := range vendor.ModelsDevProviders {
		prov, ok := v2Registry[providerKey]
		if !ok || len(prov.Models) == 0 {
			continue
		}
		ids := make([]string, 0, len(prov.Models))
		for id := range prov.Models {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			m := prov.Models[id]
			if strings.EqualFold(strings.TrimSpace(m.Status), "deprecated") || vendorCatalogTask(m.Type) == "" {
				continue
			}
			bare, _ := stripPublisherPrefixForVendor(id, vendor.Slug)
			if strings.Contains(bare, "/") || strings.Contains(bare, ":") || domain.PublicModelVendor(bare, "") != vendor.Slug {
				continue
			}
			key := canonicalCatalogDedupKey(bare, vendor.Slug, equivalences)
			fresh := byDedup[key] == nil
			upsert(bare, "", "", nil, false, "")
			if entry := byDedup[key]; entry != nil {
				entry.task = vendorCatalogTask(m.Type)
				entry.inventoryOnly = fresh || entry.nativeUpstream == "" && entry.openRouterID == ""
			}
		}
	}

	// 3b. OpenRouter v2 non-chat models (image, video, speech, transcription, embedding).
	if orV2, ok := v2Registry[PlatformOpenRouter]; ok && len(vendor.OpenRouterPublishers) > 0 {
		pubSet := make(map[string]struct{}, len(vendor.OpenRouterPublishers))
		for _, pub := range vendor.OpenRouterPublishers {
			pubSet[strings.ToLower(strings.TrimSpace(pub))] = struct{}{}
		}
		ids := make([]string, 0, len(orV2.Models))
		for id := range orV2.Models {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, fullID := range ids {
			m := orV2.Models[fullID]
			if strings.EqualFold(strings.TrimSpace(m.Status), "deprecated") || vendorCatalogTask(m.Type) == "" {
				continue
			}
			lowerFull := strings.ToLower(strings.TrimSpace(fullID))
			if strings.Contains(lowerFull, ":") {
				continue
			}
			pub, rest, ok := strings.Cut(lowerFull, "/")
			if !ok || rest == "" || strings.Contains(rest, "/") || strings.HasPrefix(rest, "~") {
				continue
			}
			if _, match := pubSet[pub]; !match {
				continue
			}
			if vendor.Slug == "deepseek" && byDedup[canonicalCatalogDedupKey(rest, vendor.Slug, equivalences)] == nil {
				continue
			}
			canonical := rest
			if domain.PublicModelVendor(rest, "") != vendor.Slug {
				canonical = lowerFull
			}
			if domain.PublicModelVendor(canonical, "") != vendor.Slug {
				continue
			}
			key := canonicalCatalogDedupKey(canonical, vendor.Slug, equivalences)
			upsert(canonical, "", "", nil, false, fullID)
			if entry := byDedup[key]; entry != nil && entry.task == "" {
				entry.task = vendorCatalogTask(m.Type)
				entry.inventoryOnly = entry.nativeUpstream == "" && entry.openRouterID == ""
			}
		}
	}

	// 4. Embedded supplement models.
	for _, raw := range vendor.Supplement {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "" {
			continue
		}
		if domain.PublicModelVendor(id, "") != vendor.Slug {
			continue
		}
		upsert(id, id, "", nil, true, "")
	}

	out := make([]vendorOfficialModel, 0, len(order))
	for _, dkey := range order {
		out = append(out, *byDedup[dkey])
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].canonical < out[j].canonical
	})
	return out
}

func (m vendorModelsDevModel) tokenCost() *vendorModelsDevCost {
	if len(m.Modalities.Output) > 0 && !slices.Equal(m.Modalities.Output, []string{"text"}) {
		return nil
	}
	return m.Cost
}

func hasPositiveCost(c *vendorModelsDevCost) bool {
	return c != nil && c.Input != nil && c.Output != nil && *c.Input >= 0 && *c.Output >= 0 && (*c.Input > 0 || *c.Output > 0)
}

func perMillionToPerToken(v *float64) *float64 {
	if v == nil || *v < 0 {
		return nil
	}
	res := *v / 1e6
	return &res
}

func relayPriorityOrder(platforms []string, priority []string) []string {
	rank := make(map[string]int, len(priority))
	for i, p := range priority {
		rank[strings.ToLower(strings.TrimSpace(p))] = i
	}
	out := append([]string(nil), platforms...)
	sort.Slice(out, func(i, j int) bool {
		ri, oki := rank[out[i]]
		rj, okj := rank[out[j]]
		if oki && okj && ri != rj {
			return ri < rj
		}
		if oki != okj {
			return oki
		}
		return out[i] < out[j]
	})
	return out
}

func vendorGroupDescription(vendor VendorCatalogEntry) string {
	return fmt.Sprintf("%s 模型。", vendor.DisplayName)
}

// Account discoveries can precede a registry release. Admit only known public
// first-party families; never publish private destinations or provider routers.
func supplementAccountModels(vendor string, models []vendorOfficialModel, idx servedRelayIndex) []vendorOfficialModel {
	known := make(map[string]bool, len(models))
	for _, model := range models {
		known[model.dedupKey] = true
	}
	for key := range idx {
		maker, id, ok := strings.Cut(key, "\x00")
		if !ok || maker != vendor || known[id] || len(id) > 200 || strings.ContainsAny(id, "/:") || shouldSkipAccountRelayModel(id) {
			continue
		}
		if domain.PublicModelVendor(id, "") != vendor || strings.HasSuffix(id, "-free") {
			continue
		}
		// Keep the short first-party DeepSeek inventory authoritative. A
		// reseller's dated deployment is not an extra official Flash model.
		if vendor == "deepseek" {
			continue
		}
		models = append(models, vendorOfficialModel{canonical: id, familyKey: compositeFamilyKey(id), dedupKey: id})
		known[id] = true
	}
	sort.Slice(models, func(i, j int) bool { return models[i].canonical < models[j].canonical })
	return models
}

// BuildVendorCatalogSyncPlan computes a pure, deterministic, idempotent plan
// for all vendor groups, the aggregate group, pricing backfills, and diffs.
func BuildVendorCatalogSyncPlan(in vendorCatalogPlanInput) VendorCatalogSyncPlan {
	aggName := strings.TrimSpace(in.AggregateGroupName)
	if aggName == "" {
		aggName = "omni-all"
	}
	plan := VendorCatalogSyncPlan{
		AggregateGroupName: aggName,
	}

	relayIdx := buildServedRelayIndex(in.Accounts, in.Spec.RelayEquivalences)
	mediaIdx := mediaTargets(in.Accounts, in.Spec.RelayEquivalences)
	publishers := publisherInventory(in.Accounts, in.Spec)

	// Build each vendor group plan.
	vendorPlans := make([]VendorGroupPlan, 0, len(in.Spec.Vendors))
	for _, vendor := range in.Spec.Vendors {
		slug := strings.ToLower(strings.TrimSpace(vendor.Slug))
		if slug == "" {
			continue
		}
		nativePlatform := strings.ToLower(strings.TrimSpace(vendor.NativePlatform))
		if nativePlatform != "" && !isAcceptedVendorTargetPlatform(nativePlatform) {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("vendor %q native_platform %q is not an accepted concrete target platform; dropped", slug, nativePlatform))
			nativePlatform = ""
		}

		officialModels := collectVendorOfficialModels(vendor, in.Registry, in.Labs, in.V2Registry, in.Spec.RelayEquivalences)
		officialModels = appendPublisherInventory(officialModels, publishers[slug])
		officialModels = supplementAccountModels(slug, officialModels, relayIdx)
		if len(officialModels) == 0 {
			continue
		}

		gp := VendorGroupPlan{
			Slug:                  slug,
			DisplayName:           vendor.DisplayName,
			Description:           vendorGroupDescription(vendor),
			NativePlatform:        nativePlatform,
			AllowMessagesDispatch: vendor.AllowMessagesDispatch,
			TargetPlatforms:       make(map[string]struct{}),
		}

		claimedNames := make(map[string]struct{})

		for _, om := range officialModels {
			if task := generationTask(om.canonical); task != "" && (slug == "openai" || slug == "xai" || slug == "google") {
				om.task = task
				om.inventoryOnly = true
			}
			if _, dup := claimedNames[om.canonical]; dup {
				continue
			}
			claimedNames[om.canonical] = struct{}{}

			targets := make([]CompositeRouteTarget, 0, 6)
			seenPlatform := make(map[string]struct{})
			servedSpellings := make([]string, 0, 6)

			if om.inventoryOnly {
				matches := mediaIdx[om.task+"\x00"+slug+"\x00"+om.dedupKey]
				platforms := make([]string, 0, len(matches))
				for platform := range matches {
					platforms = append(platforms, platform)
				}
				order := append([]string{nativePlatform}, in.Spec.RelayPriority...)
				for _, platform := range relayPriorityOrder(platforms, order) {
					if len(targets) == CompositeTargetMaxCount {
						break
					}
					targets = append(targets, CompositeRouteTarget{Position: len(targets), Enabled: true,
						TargetPlatform: platform, UpstreamModel: matches[platform]})
					gp.TargetPlatforms[platform] = struct{}{}
					servedSpellings = append(servedSpellings, matches[platform])
				}
			} else {
				// 1. Native platform first (always present even with zero accounts).
				nativeUpstream := om.nativeUpstream
				if nativePlatform != "" && nativeUpstream != "" {
					targets = append(targets, CompositeRouteTarget{
						Position:       len(targets),
						Enabled:        true,
						TargetPlatform: nativePlatform,
						UpstreamModel:  nativeUpstream,
					})
					seenPlatform[nativePlatform] = struct{}{}
					gp.TargetPlatforms[nativePlatform] = struct{}{}
					if hasPositiveCost(om.nativeCost) {
						gp.PricingCandidates = append(gp.PricingCandidates, VendorPricingCandidate{
							Platform:        nativePlatform,
							Model:           nativeUpstream,
							InputPrice:      perMillionToPerToken(om.nativeCost.Input),
							OutputPrice:     perMillionToPerToken(om.nativeCost.Output),
							CacheReadPrice:  perMillionToPerToken(om.nativeCost.CacheRead),
							CacheWritePrice: perMillionToPerToken(om.nativeCost.CacheWrite),
						})
					}
				}

				// Give each observed platform one slot before adding additional wire IDs.
				matches := relayIdx[slug+"\x00"+om.dedupKey]
				platforms := make([]string, 0, len(matches))
				for platform, names := range matches {
					platforms = append(platforms, platform)
					sort.Slice(names, func(i, j int) bool { return preferRelaySpelling(names[i], names[j]) })
				}
				platforms = relayPriorityOrder(platforms, append([]string{nativePlatform}, in.Spec.RelayPriority...))
				var alternates []CompositeRouteTarget
				for _, platform := range platforms {
					first := true
					for _, spelling := range matches[platform] {
						if platform == nativePlatform && spelling == nativeUpstream {
							continue
						}
						target := CompositeRouteTarget{Enabled: true, TargetPlatform: platform, UpstreamModel: spelling}
						if !first || len(targets) == CompositeTargetMaxCount {
							alternates = append(alternates, target)
							continue
						}
						first = false
						targets = append(targets, target)
						seenPlatform[platform] = struct{}{}
						gp.TargetPlatforms[platform] = struct{}{}
						servedSpellings = append(servedSpellings, spelling)
					}
				}
				for _, target := range alternates {
					if len(targets) == CompositeTargetMaxCount {
						plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: reached the %d-target limit", om.canonical, CompositeTargetMaxCount))
						break
					}
					targets = append(targets, target)
					servedSpellings = append(servedSpellings, target.UpstreamModel)
				}

				// Catalog evidence supplies OpenRouter's exact spelling before an
				// account exists. Never synthesize a callable relay model ID.
				if om.openRouterID != "" && len(targets) < CompositeTargetMaxCount {
					if _, exists := seenPlatform[PlatformOpenRouter]; !exists {
						targets = append(targets, CompositeRouteTarget{
							Position: len(targets), Enabled: true,
							TargetPlatform: PlatformOpenRouter, UpstreamModel: om.openRouterID,
						})
						gp.TargetPlatforms[PlatformOpenRouter] = struct{}{}
					}
					if hasPositiveCost(om.openRouterCost) {
						gp.PricingCandidates = append(gp.PricingCandidates, VendorPricingCandidate{
							Platform: PlatformOpenRouter, Model: om.openRouterID,
							InputPrice: perMillionToPerToken(om.openRouterCost.Input), OutputPrice: perMillionToPerToken(om.openRouterCost.Output),
							CacheReadPrice: perMillionToPerToken(om.openRouterCost.CacheRead), CacheWritePrice: perMillionToPerToken(om.openRouterCost.CacheWrite),
						})
					}
				}
			}
			callable := len(targets) > 0
			if !callable && om.inventoryOnly {
				// Keep discovered names for a future adapter or account refresh, but
				// do not enable speech/video/etc. from chat-only evidence.
				pending := relayIdx[slug+"\x00"+om.dedupKey]
				platforms := make([]string, 0, len(pending))
				for platform := range pending {
					platforms = append(platforms, platform)
				}
				for _, platform := range relayPriorityOrder(platforms, in.Spec.RelayPriority) {
					if len(targets) == CompositeTargetMaxCount {
						break
					}
					names := pending[platform]
					sort.Strings(names)
					targets = append(targets, CompositeRouteTarget{Position: len(targets), Enabled: true, TargetPlatform: platform, UpstreamModel: names[0]})
					gp.TargetPlatforms[platform] = struct{}{}
				}
			}
			if len(targets) == 0 {
				// A disabled inventory row still needs a concrete platform.
				targets = []CompositeRouteTarget{{Enabled: true, TargetPlatform: PlatformOpenRouter, UpstreamModel: om.canonical}}
			}

			// Compute valid, collision-free aliases.
			aliasCandidates := make([]string, 0, len(om.variantAliases)+len(servedSpellings)+4)
			aliasCandidates = append(aliasCandidates, om.variantAliases...)
			aliasCandidates = append(aliasCandidates, servedSpellings...)
			if prefix := strings.ToLower(strings.TrimSpace(vendor.OpenRouterPrefix)); prefix != "" {
				aliasCandidates = append(aliasCandidates, prefix+"/"+om.canonical)
			}
			for _, pub := range vendor.OpenRouterPublishers {
				pub = strings.ToLower(strings.TrimSpace(pub))
				if pub != "" {
					aliasCandidates = append(aliasCandidates, pub+"/"+om.canonical)
				}
			}
			eqAliases := make([]string, 0, 2)
			for eqAlias, eqTarget := range in.Spec.RelayEquivalences {
				if strings.EqualFold(strings.TrimSpace(eqTarget), om.canonical) {
					eqAliases = append(eqAliases, eqAlias)
				}
			}
			sort.Strings(eqAliases)
			aliasCandidates = append(aliasCandidates, eqAliases...)
			if om.canonical == "deepseek-flash" {
				aliasCandidates = append(aliasCandidates, "deepseek-v4.1-flash", "deepseek/deepseek-v4.1-flash")
			}

			aliases := selectValidAliases(om.canonical, om.familyKey, aliasCandidates, claimedNames)
			for _, a := range aliases {
				claimedNames[strings.ToLower(a)] = struct{}{}
			}

			notes := vendorCatalogManagedRoute
			if om.task != "" {
				notes += ": " + om.task
			}
			routeInput := CompositeRouteInput{
				PublicModel:    om.canonical,
				Aliases:        aliases,
				MatchType:      CompositeRouteMatchExact,
				TargetPlatform: targets[0].TargetPlatform,
				UpstreamModel:  targets[0].UpstreamModel,
				Endpoint:       CompositeRouteEndpointAny,
				Priority:       100,
				Enabled:        callable,
				Notes:          notes,
				Targets:        targets,
			}
			normalized, err := normalizeCompositeRouteInput(routeInput)
			if err != nil {
				// Retry without aliases if any edge-case alias failed validation.
				routeInput.Aliases = nil
				normalized, err = normalizeCompositeRouteInput(routeInput)
				if err != nil {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("vendor %q skipped invalid route %q: %v", slug, om.canonical, err))
					continue
				}
			}
			if in.RelayFirst && normalized.Enabled && nativePlatform != "" {
				normalized = relayFirstRoute(normalized, nativePlatform)
			}
			gp.Routes = append(gp.Routes, normalized)
		}

		if len(gp.Routes) > 0 {
			vendorPlans = append(vendorPlans, gp)
		}
	}

	// Build aggregate group ("omni-all") as union of all vendor groups.
	agg := VendorGroupPlan{
		Slug:                  aggName,
		DisplayName:           aggName,
		Description:           "浏览和调用多家厂商的模型。",
		AllowMessagesDispatch: true,
		IsAggregate:           true,
	}
	canonicalNames := make(map[string]struct{})
	for _, vendor := range vendorPlans {
		for _, route := range vendor.Routes {
			canonicalNames[strings.ToLower(route.PublicModel)] = struct{}{}
		}
	}
	aggregateClaims := make(map[string]struct{})
	pricingSeen := make(map[string]struct{})

	for _, vp := range vendorPlans {
		for _, r := range vp.Routes {
			pubKey := strings.ToLower(r.PublicModel)
			if _, exists := aggregateClaims[pubKey]; exists {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("aggregate group skipped duplicate model %q from vendor %q", r.PublicModel, vp.Slug))
				continue
			}
			aggregateClaims[pubKey] = struct{}{}
			cleanAliases := make([]string, 0, len(r.Aliases))
			for _, a := range r.Aliases {
				ak := strings.ToLower(a)
				_, canonical := canonicalNames[ak]
				_, used := aggregateClaims[ak]
				if canonical || used {
					continue
				}
				aggregateClaims[ak] = struct{}{}
				cleanAliases = append(cleanAliases, a)
			}
			cloned := r
			cloned.Aliases = cleanAliases
			cloned.Targets = append([]CompositeRouteTarget(nil), r.Targets...)
			agg.Routes = append(agg.Routes, cloned)
		}
		for _, pc := range append(slices.Clone(vp.PricingCandidates), relayPriceCandidates(vp)...) {
			pkey := strings.ToLower(pc.Platform) + "\x00" + normalizeChannelPricingModelName(pc.Model)
			if _, ok := pricingSeen[pkey]; ok {
				continue
			}
			pricingSeen[pkey] = struct{}{}
			agg.PricingCandidates = append(agg.PricingCandidates, pc)
		}
	}

	// Filter missing pricing additions against the aggregate channel.
	if in.AggregateChannel != nil {
		existingPrices := indexChannelPricingKeys(in.AggregateChannel)
		for _, pc := range agg.PricingCandidates {
			key := strings.ToLower(pc.Platform) + "\x00" + normalizeChannelPricingModelName(pc.Model)
			if !hasVendorChannelPrice(existingPrices, key) {
				plan.PricingAdditions = append(plan.PricingAdditions, pc)
			}
		}
	}

	// Compute group diffs against existing groups & routes.
	groupByName := make(map[string]Group, len(in.ExistingGroups))
	for _, g := range in.ExistingGroups {
		key := strings.ToLower(strings.TrimSpace(g.Name))
		if prev, ok := groupByName[key]; !ok || (prev.Platform != PlatformComposite && g.Platform == PlatformComposite) {
			groupByName[key] = g
		}
	}
	allPlans := make([]VendorGroupPlan, 0, len(vendorPlans)+1)
	allPlans = append(allPlans, vendorPlans...)
	if len(agg.Routes) > 0 {
		allPlans = append(allPlans, agg)
	}
	for i := range allPlans {
		gp := &allPlans[i]
		existing, found := findExistingVendorGroup(*gp, in.ExistingGroups, groupByName)
		var existingRoutes []CompositeModelRoute
		if found {
			existingRoutes = in.ExistingRoutes[existing.ID]
		}
		ops, allowlist := planVendorGroupRoutes(*gp, existingRoutes, existing.ModelAllowlist, in.GroupsWithKeyRules[existing.ID])
		gp.Allowlist = allowlist
		diff := VendorGroupDiff{
			Name:          gp.Slug,
			IsAggregate:   gp.IsAggregate,
			CreateGroup:   !found,
			TotalRoutes:   len(gp.Routes),
			RoutesAdded:   len(ops.create),
			RoutesUpdated: len(ops.update),
			RoutesRemoved: len(ops.remove),
		}
		if found {
			diff.GroupID = existing.ID
			diff.UpdateGroup = groupNeedsUpdate(existing, *gp)
		}
		for _, r := range ops.create {
			diff.AddedModels = append(diff.AddedModels, r.PublicModel)
		}
		for _, u := range ops.update {
			diff.UpdatedModels = append(diff.UpdatedModels, u.input.PublicModel)
		}
		for _, r := range ops.remove {
			diff.RemovedModels = append(diff.RemovedModels, r.PublicModel)
		}
		plan.GroupDiffs = append(plan.GroupDiffs, diff)
		plan.routeOps = append(plan.routeOps, ops)
	}
	plan.VendorGroups = allPlans[:len(vendorPlans)]
	plan.AggregateGroup = agg
	if len(agg.Routes) > 0 {
		plan.AggregateGroup = allPlans[len(vendorPlans)]
	}

	return plan
}

func selectValidAliases(canonical, familyKey string, candidates []string, claimed map[string]struct{}) []string {
	if len(candidates) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, raw := range candidates {
		alias := strings.TrimSpace(raw)
		key := strings.ToLower(alias)
		if alias == "" || len(alias) > 200 || strings.ContainsAny(alias, "*? \r\n\t") {
			continue
		}
		if key == strings.ToLower(canonical) {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		if _, taken := claimed[key]; taken {
			continue
		}
		if compositeFamilyKey(alias) != familyKey {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, alias)
	}
	sort.Strings(out)
	if len(out) > 32 {
		out = out[:32]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func buildSortedAllowlist(set map[string]string) GroupModelAllowlist {
	if len(set) == 0 {
		return GroupModelAllowlist{}
	}
	models := make([]string, 0, len(set))
	for _, m := range set {
		models = append(models, m)
	}
	sort.Strings(models)
	return GroupModelAllowlist{
		Enabled: true,
		Models:  models,
	}
}

func findExistingVendorGroup(gp VendorGroupPlan, all []Group, byName map[string]Group) (Group, bool) {
	if g, ok := byName[strings.ToLower(strings.TrimSpace(gp.Slug))]; ok {
		return g, true
	}
	if gp.IsAggregate {
		// Support numeric group ID configured in vendor_catalog_sync_aggregate_group.
		for _, g := range all {
			if fmt.Sprintf("%d", g.ID) == strings.TrimSpace(gp.Slug) {
				return g, true
			}
		}
	}
	return Group{}, false
}

func groupNeedsUpdate(existing Group, desired VendorGroupPlan) bool {
	if existing.Platform != PlatformComposite {
		return true
	}
	if desired.AllowMessagesDispatch && !existing.AllowMessagesDispatch {
		return true
	}
	if existing.ModelAllowlist.Enabled != desired.Allowlist.Enabled {
		return true
	}
	existingModels := make([]string, 0, len(existing.ModelAllowlist.Models))
	for _, m := range existing.ModelAllowlist.Models {
		if trimmed := strings.TrimSpace(m); trimmed != "" {
			existingModels = append(existingModels, strings.ToLower(trimmed))
		}
	}
	sort.Strings(existingModels)
	desiredModels := make([]string, 0, len(desired.Allowlist.Models))
	for _, m := range desired.Allowlist.Models {
		desiredModels = append(desiredModels, strings.ToLower(strings.TrimSpace(m)))
	}
	sort.Strings(desiredModels)
	return !slices.Equal(existingModels, desiredModels)
}

func vendorRouteName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// Only the exact notes generated by the catalog establish ownership.
func vendorSyncOwnsRoute(route CompositeModelRoute) bool {
	if route.MatchType != CompositeRouteMatchExact || route.Endpoint != CompositeRouteEndpointAny {
		return false
	}
	if route.Notes == vendorCatalogManagedRoute {
		return true
	}
	task, ok := strings.CutPrefix(route.Notes, vendorCatalogManagedRoute+": ")
	return ok && vendorCatalogTask(task) != ""
}

func vendorTargetHasPolicy(target CompositeRouteTarget) bool {
	return !target.Enabled || target.AccountType != "" || target.Region != "" || target.Provider != "" ||
		target.LatencyPreference == CompositeTargetLatencyLowLatency || target.AffinityTTLSeconds != 0 ||
		(target.SchedulingWeight != 0 && target.SchedulingWeight != CompositeTargetDefaultWeight)
}

func losesVendorTargetPolicy(cur CompositeModelRoute, want CompositeRouteInput) bool {
	targets := cur.Targets
	if len(targets) == 0 {
		targets = cur.EffectiveTargets()
	}
	for _, saved := range targets {
		if vendorTargetHasPolicy(saved) && !slices.ContainsFunc(want.Targets, func(target CompositeRouteTarget) bool {
			return saved.TargetPlatform == target.TargetPlatform && saved.UpstreamModel == target.UpstreamModel
		}) {
			return true
		}
	}
	return false
}

func equivalentLegacyVendorAlias(cur CompositeModelRoute, want CompositeRouteInput) bool {
	// A reviewed alias can replace an unmarked old exact row when it serves
	// the same ordered targets with the default priority and no extra names.
	if cur.Endpoint != CompositeRouteEndpointAny || cur.Notes != "" || len(cur.Aliases) != 0 ||
		!cur.Enabled || !want.Enabled || cur.Priority != 100 || cur.Priority != want.Priority ||
		compositeFamilyKey(cur.PublicModel) != compositeFamilyKey(want.PublicModel) {
		return false
	}
	targets := cur.Targets
	if len(targets) == 0 {
		targets = cur.EffectiveTargets()
	}
	return slices.Equal(targets, want.Targets)
}

func planVendorGroupRoutes(group VendorGroupPlan, existing []CompositeModelRoute, current GroupModelAllowlist, keepLegacy bool) (vendorSyncRouteOp, GroupModelAllowlist) {
	var ops vendorSyncRouteOp
	var protected []CompositeModelRoute
	allows := current.compileForCatalog()
	wanted := make(map[string]CompositeRouteInput, len(group.Routes))
	for _, route := range group.Routes {
		wanted[vendorRouteName(route.PublicModel)] = route
	}

	managed := make(map[string]CompositeModelRoute, len(existing))
	canonicals := make(map[string][]CompositeModelRoute)
	activeAliases := make(map[string]bool)
	disabledAliases := make(map[string]bool)
	deniedNames := make(map[string]bool)
	for _, route := range existing {
		key := vendorRouteName(route.PublicModel)
		if vendorSyncOwnsRoute(route) {
			want, found := wanted[key]
			switch {
			case !found && route.Priority == 100 && !losesVendorTargetPolicy(route, want):
				ops.remove = append(ops.remove, route)
				continue
			case found && (!want.Enabled || !losesVendorTargetPolicy(route, want)):
				if _, duplicate := managed[key]; !duplicate {
					managed[key] = route
					continue
				}
			}
		}
		protected = append(protected, route)
	}

	// A kept route also reserves its aliases. Propagate any such claims
	// before processing the desired set so its iteration order cannot matter.
	protectManaged := func(key string) {
		if route, ok := managed[key]; ok {
			protected = append(protected, route)
			delete(managed, key)
		}
	}
	reserveDeniedName := func(name string) {
		if !allows(name) {
			for _, candidate := range groupModelAllowlistCandidates(name) {
				deniedNames[candidate] = true
			}
		}
	}
	for i := 0; i < len(protected); i++ {
		route := protected[i]
		if route.MatchType != CompositeRouteMatchExact {
			continue
		}
		key := vendorRouteName(route.PublicModel)
		canonicals[key] = append(canonicals[key], route)
		if route.Endpoint == CompositeRouteEndpointAny {
			protectManaged(key)
		}
		reserveDeniedName(route.PublicModel)
		for _, alias := range route.Aliases {
			reserveDeniedName(alias)
			key := vendorRouteName(alias)
			if route.Enabled {
				activeAliases[key] = true
				protectManaged(key)
			} else {
				disabledAliases[key] = true
			}
		}
	}

	names := make(map[string]string)
	publish := func(name string) {
		key := vendorRouteName(name)
		if deniedNames[key] {
			return
		}
		if group.IsAggregate {
			name = key
		}
		names[key] = name
	}
	for _, want := range group.Routes {
		key := vendorRouteName(want.PublicModel)
		cur, found := managed[key]
		if activeAliases[key] || slices.ContainsFunc(canonicals[key], func(route CompositeModelRoute) bool {
			return route.Endpoint == CompositeRouteEndpointAny
		}) {
			continue
		}
		// A disabled alias reserves new names. Existing managed routes can
		// still refresh. Publishing a name also affects every endpoint.
		if !found && (disabledAliases[key] || deniedNames[key]) {
			continue
		}
		if found {
			saved := cur
			if len(saved.Targets) == 0 && saved.AccountType != "" {
				saved.Targets = saved.EffectiveTargets()
			}
			if !want.Enabled && losesVendorTargetPolicy(saved, want) {
				// An unavailable inventory placeholder must close the route, but
				// must not discard the operator's target settings on its way out.
				want.TargetPlatform, want.UpstreamModel, want.AccountType = cur.TargetPlatform, cur.UpstreamModel, cur.AccountType
				want.Targets = cur.Targets
			} else {
				want = preserveVendorTargetOrder(saved, want)
			}
			want.Priority = cur.Priority
			want.PublicModel = cur.PublicModel
		}
		publish(want.PublicModel)
		want.Aliases = slices.DeleteFunc(slices.Clone(want.Aliases), func(alias string) bool {
			key := vendorRouteName(alias)
			retained := slices.ContainsFunc(cur.Aliases, func(saved string) bool {
				return vendorRouteName(saved) == key
			})
			if activeAliases[key] || (!retained && (disabledAliases[key] || deniedNames[key])) {
				return true
			}
			owners := canonicals[key]
			var legacy *CompositeModelRoute
			for i := range owners {
				owner := &owners[i]
				if retained && !owner.Enabled {
					continue
				}
				if keepLegacy || legacy != nil || deniedNames[key] || !allows(owner.PublicModel) || !equivalentLegacyVendorAlias(*owner, want) {
					return true
				}
				legacy = owner
			}
			if legacy != nil {
				ops.remove = append(ops.remove, *legacy)
			}
			publish(alias)
			return false
		})
		if !found {
			ops.create = append(ops.create, want)
		} else if !compositeRouteMatchesDesired(cur, want) {
			ops.update = append(ops.update, struct {
				current CompositeModelRoute
				input   CompositeRouteInput
			}{current: cur, input: want})
		}
	}
	return ops, reconcileVendorAllowlist(current, names, protected, ops)
}

func reconcileVendorAllowlist(current GroupModelAllowlist, names map[string]string, protected []CompositeModelRoute, ops vendorSyncRouteOp) GroupModelAllowlist {
	retired := make(map[string]bool)
	for _, route := range ops.remove {
		retired[vendorRouteName(route.PublicModel)] = true
		for _, alias := range route.Aliases {
			retired[vendorRouteName(alias)] = true
		}
	}
	for _, update := range ops.update {
		for _, alias := range update.current.Aliases {
			retired[vendorRouteName(alias)] = true
		}
	}
	// If all catalog names were reserved, an unrestricted group stays unrestricted.
	if len(names) == 0 && !current.Enabled {
		return current
	}
	willAllow := buildSortedAllowlist(names).compileForCatalog()
	for _, route := range protected {
		switch route.MatchType {
		case CompositeRouteMatchExact:
			for _, name := range append([]string{route.PublicModel}, route.Aliases...) {
				if current.Enabled {
					// Keep any saved entry that still admits a protected route.
					for _, candidate := range groupModelAllowlistCandidates(name) {
						delete(retired, candidate)
					}
				} else if key := vendorRouteName(name); key != "" && !willAllow(name) {
					names[key] = name
				}
			}
		case CompositeRouteMatchPrefix:
			if !current.Enabled && route.Enabled {
				prefix := strings.TrimSpace(route.PublicModel)
				if strings.Contains(prefix, "*") {
					// The allowlist cannot represent this literal route prefix.
					return current
				}
				if prefix != "" {
					names[vendorRouteName(prefix)+"*"] = prefix + "*"
				}
			}
		}
	}
	if current.Enabled {
		for _, entry := range current.Models {
			if key := vendorRouteName(entry); key != "" && !retired[key] {
				names[key] = strings.TrimSpace(entry)
			}
		}
	}
	if len(names) == 0 {
		return current
	}
	return buildSortedAllowlist(names)
}

func compositeRouteMatchesDesired(cur CompositeModelRoute, want CompositeRouteInput) bool {
	if cur.MatchType != want.MatchType || cur.Endpoint != want.Endpoint || cur.Enabled != want.Enabled || cur.Notes != want.Notes {
		return false
	}
	curTargets := cur.Targets
	if len(curTargets) == 0 {
		curTargets = cur.EffectiveTargets()
	}
	if len(curTargets) != len(want.Targets) {
		return false
	}
	for i := range curTargets {
		a, b := curTargets[i], want.Targets[i]
		if a.Enabled != b.Enabled || a.TargetPlatform != b.TargetPlatform || a.AccountType != b.AccountType || a.UpstreamModel != b.UpstreamModel {
			return false
		}
	}
	curAliases := make([]string, len(cur.Aliases))
	for i, a := range cur.Aliases {
		curAliases[i] = strings.ToLower(strings.TrimSpace(a))
	}
	wantAliases := make([]string, len(want.Aliases))
	for i, a := range want.Aliases {
		wantAliases[i] = strings.ToLower(strings.TrimSpace(a))
	}
	sort.Strings(curAliases)
	sort.Strings(wantAliases)
	return slices.Equal(curAliases, wantAliases)
}

func hasVendorChannelPrice(keys map[string]struct{}, key string) bool {
	if _, exact := keys[key]; exact {
		return true
	}
	for pattern := range keys {
		if prefix, wildcard := strings.CutSuffix(pattern, "*"); wildcard && strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func indexChannelPricingKeys(ch *Channel) map[string]struct{} {
	keys := make(map[string]struct{})
	if ch == nil {
		return keys
	}
	for _, mp := range ch.ModelPricing {
		plat := strings.ToLower(strings.TrimSpace(mp.Platform))
		for _, m := range mp.Models {
			norm := normalizeChannelPricingModelName(m)
			if norm != "" {
				keys[plat+"\x00"+norm] = struct{}{}
			}
		}
	}
	return keys
}

// planAccountGroupBindings appends memberships. Temporary model catalog or
// scheduling changes must not remove an operator's existing account bindings.
func planAccountGroupBindings(
	accounts []Account,
	vendorPlans []VendorGroupPlan,
	managedGroupIDs map[string]int64,
	aggregateGroupID int64,
	aggregateGroupName string,
) []VendorAccountBindingChange {
	managedIDSet := make(map[int64]string, len(managedGroupIDs)+1)
	platformVendorGroupIDs := make(map[string][]int64)
	for _, vp := range vendorPlans {
		gid, ok := managedGroupIDs[vp.Slug]
		if !ok || gid <= 0 {
			continue
		}
		managedIDSet[gid] = vp.Slug
		for plat := range vp.TargetPlatforms {
			platformVendorGroupIDs[plat] = append(platformVendorGroupIDs[plat], gid)
		}
	}
	if aggregateGroupID > 0 {
		managedIDSet[aggregateGroupID] = aggregateGroupName
	}

	changes := make([]VendorAccountBindingChange, 0)
	for i := range accounts {
		acc := &accounts[i]
		if acc.IsShadow() {
			continue
		}
		targetGids := platformVendorGroupIDs[acc.Platform]
		desiredManaged := make(map[int64]struct{}, len(targetGids)+1)
		for _, gid := range targetGids {
			desiredManaged[gid] = struct{}{}
		}
		if len(targetGids) > 0 && aggregateGroupID > 0 {
			desiredManaged[aggregateGroupID] = struct{}{}
		}

		currentSet := make(map[int64]struct{}, len(acc.GroupIDs))
		for _, gid := range acc.GroupIDs {
			currentSet[gid] = struct{}{}
		}

		desiredList := slices.Clone(acc.GroupIDs)
		var added []string
		missingIDs := make([]int64, 0)
		for gid := range desiredManaged {
			if _, have := currentSet[gid]; !have {
				missingIDs = append(missingIDs, gid)
			}
		}
		slices.Sort(missingIDs)
		for _, gid := range missingIDs {
			desiredList = append(desiredList, gid)
			added = append(added, managedIDSet[gid])
		}

		if len(added) == 0 {
			continue
		}
		sort.Strings(added)
		changes = append(changes, VendorAccountBindingChange{
			AccountID:   acc.ID,
			AccountName: acc.Name,
			Platform:    acc.Platform,
			AddedGroups: added,
			DesiredIDs:  desiredList,
		})
	}
	return changes
}

// Match only explicitly configured same-model fallback names. A reviewed
// provider-specific price always wins, including a zero price. Do not infer
// special service tiers, flat media fees or a paid price for a free lane.
func relayPriceCandidates(g VendorGroupPlan) []VendorPricingCandidate {
	if g.NativePlatform == "" {
		return nil
	}
	byName := map[string]VendorPricingCandidate{}
	for _, p := range g.PricingCandidates {
		if p.Platform == g.NativePlatform && p.InputPrice != nil && p.OutputPrice != nil {
			byName[normalizeChannelPricingModelName(p.Model)] = p
		}
	}
	var result []VendorPricingCandidate
	for _, r := range g.Routes {
		if !r.Enabled || r.Notes != vendorCatalogManagedRoute {
			continue
		}
		nativeIndex := slices.IndexFunc(r.Targets, func(t CompositeRouteTarget) bool { return t.TargetPlatform == g.NativePlatform && t.Enabled })
		nativeName := r.UpstreamModel
		if nativeIndex >= 0 {
			nativeName = r.Targets[nativeIndex].UpstreamModel
		} else if r.TargetPlatform != g.NativePlatform {
			continue
		}
		price, ok := byName[normalizeChannelPricingModelName(nativeName)]
		if !ok {
			continue
		}
		for _, target := range r.Targets {
			if !target.Enabled || target.TargetPlatform == g.NativePlatform || target.UpstreamModel == "" {
				continue
			}
			switch target.TargetPlatform {
			case PlatformOpenRouter, PlatformKilo, PlatformOpenCodeGo, PlatformCommandCode:
				continue
			}
			if strings.HasSuffix(target.UpstreamModel, ":free") || strings.HasSuffix(target.UpstreamModel, "-free") {
				continue
			}
			copy := price
			copy.Platform, copy.Model = target.TargetPlatform, target.UpstreamModel
			result = append(result, copy)
		}
	}
	return result
}

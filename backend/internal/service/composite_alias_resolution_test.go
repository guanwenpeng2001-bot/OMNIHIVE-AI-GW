package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/identity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func aliasFixtureRoute() CompositeModelRoute {
	return CompositeModelRoute{ID: 1, GroupID: 9, MatchType: CompositeRouteMatchExact, PublicModel: "deepseek-v4.1-flash", Aliases: []string{"deepseek/deepseek-v4.1-flash"}, Enabled: true, Endpoint: CompositeRouteEndpointAny, TargetPlatform: PlatformWorkBuddy, Targets: []CompositeRouteTarget{
		{Enabled: true, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "deepseek-v4.1-flash"},
		{Position: 1, Enabled: true, TargetPlatform: PlatformCommandCode, UpstreamModel: "deepseek/deepseek-v4.1-flash"},
	}}
}

func TestCompositeAliasResolution(t *testing.T) {
	route := aliasFixtureRoute()
	prefix := CompositeModelRoute{GroupID: 9, ID: 2, Enabled: true, PublicModel: "deepseek/", TargetPlatform: PlatformOpenRouter, MatchType: CompositeRouteMatchPrefix}
	repo := compositeRouteRepoStub{routes: []CompositeModelRoute{prefix, route}}
	resolver := NewCompositeRouteResolver(repo)
	alias := "DeepSeek/DeepSeek-V4.1-Flash"
	decision, err := resolver.Resolve(t.Context(), 9, alias, "chat_completions")
	require.NoError(t, err)
	require.Equal(t, route.PublicModel, decision.PublicModel)
	require.Equal(t, alias, decision.RequestedAlias)
	require.Equal(t, route.Targets, decision.Targets)
	ctx := WithCompositeRouteDecision(t.Context(), decision)
	ctx = WithCompositeTargetSelectionContext(ctx, decision.Targets[1])
	ctx = WithCompositeUsageContext(context.Background(), ctx)
	req, ok := aliasRequestFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, alias, req.requested)
	require.Equal(t, route.Aliases[0], servedAliasModel(ctx, &Account{Platform: PlatformCommandCode}, ""))
	require.Empty(t, servedAliasModel(context.Background(), &Account{Platform: PlatformCommandCode}, "upstream"))
	exact := CompositeModelRoute{GroupID: 9, ID: 3, Enabled: true, PublicModel: route.Aliases[0], TargetPlatform: PlatformDeepseek, MatchType: CompositeRouteMatchExact}
	repo.routes = append(repo.routes, exact)
	got, ok := matchCompositeRoute(repo.routes, route.Aliases[0], "chat_completions")
	require.True(t, ok)
	require.Equal(t, exact.ID, got.ID)
	got, ok = matchCompositeRoute(repo.routes[:2], route.Aliases[0], "chat_completions")
	require.True(t, ok)
	require.Equal(t, route.ID, got.ID)
	for _, suffix := range []string{"-fast", "-lite", "-vision-exp", "-1017", ":free", "-free", "-ultrafast"} {
		require.NotEqual(t, compositeFamilyKey(route.PublicModel), compositeFamilyKey(route.Aliases[0]+suffix))
		require.False(t, compositeAliasMatches(route, route.Aliases[0]+suffix))
	}
	restricted := withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{KeyExclude: []string{route.PublicModel}})
	blocked, err := resolver.Resolve(restricted, 9, route.Aliases[0], "chat_completions")
	require.NoError(t, err)
	require.False(t, blocked.Matched)
}

func TestCompositeAliasVisibleThroughSecondaryTarget(t *testing.T) {
	route := aliasFixtureRoute()
	account := catalogEvidenceAccount(23, PlatformCommandCode, route.Aliases[0])
	account.GroupIDs = []int64{9}
	group := Group{ID: 9, Platform: PlatformComposite}
	routes := &visiblePolicyRouteRepo{routes: []CompositeModelRoute{route}}
	gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: NewCompositeRouteResolver(routes)}
	view, err := gateway.VisibleModels(t.Context(), &group.ID, PlatformComposite)
	require.NoError(t, err)
	require.Equal(t, []string{route.PublicModel}, view.Models)
	require.Equal(t, route.PublicModel, view.Aliases[route.Aliases[0]])
	require.Equal(t, route.Aliases[0], view.Bindings[route.PublicModel][0].UpstreamModel)
	for _, id := range view.Models {
		for _, ep := range view.ExecutableEndpoints[id] {
			d, err := gateway.compositeResolver.Resolve(t.Context(), group.ID, id, ep)
			require.NoError(t, err)
			require.True(t, d.Matched)
		}
	}
	routes.routes[0].Targets[1].Enabled = false
	view, err = gateway.VisibleModels(t.Context(), &group.ID, PlatformComposite)
	require.NoError(t, err)
	require.Empty(t, view.Models)
}

func TestCompositeFallbackVisibleWithoutPublishedAliases(t *testing.T) {
	route := aliasFixtureRoute()
	route.Aliases = nil
	account := catalogEvidenceAccount(23, PlatformCommandCode, route.Targets[1].UpstreamModel)
	account.GroupIDs = []int64{9}
	group := Group{ID: 9, Platform: PlatformComposite, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{route.PublicModel}}}
	gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: NewCompositeRouteResolver(&visiblePolicyRouteRepo{routes: []CompositeModelRoute{route}})}
	view, err := gateway.VisibleModels(t.Context(), &group.ID, PlatformComposite)
	require.NoError(t, err)
	require.Equal(t, []string{route.PublicModel}, view.Models)
	require.Equal(t, route.Targets[1].UpstreamModel, view.Bindings[route.PublicModel][0].UpstreamModel)
}

func TestCompositeUnknownModelDispatch(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("api_key", &APIKey{Group: &Group{ID: 9, Platform: PlatformComposite}}) }, CompositeTargetPlatformMiddleware(NewCompositeRouteResolver(nil)))
	router.POST("/v1/chat/completions", NewGatewayActionDispatch(nil).Handler("chat"))
	for _, tc := range []struct {
		body   string
		status int
	}{{`{"model":"unknown-private-model"}`, 404}, {`{}`, 400}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code, rec.Body.String())
		if tc.status == 404 {
			require.Contains(t, rec.Body.String(), "model_not_found")
			require.NotContains(t, rec.Body.String(), "composite")
		}
	}
}

func TestCompositeAliasFamilyValidation(t *testing.T) {
	input := CompositeRouteInput{PublicModel: "deepseek-v4.1-flash", MatchType: "exact", TargetPlatform: PlatformWorkBuddy, Aliases: []string{" deepseek/deepseek-v4.1-flash "}}
	route, err := compositeRouteFromInput(2, input)
	require.NoError(t, err)
	require.Equal(t, []string{"deepseek/deepseek-v4.1-flash"}, route.Aliases)
	for _, alias := range []string{"*", "", "DeepSeek-V4.1-Flash", "deepseek/deepseek-v4-flash", "deepseek/deepseek-v4.1-flash-free", "deepseek/deepseek-v4.1-flash:free", "deepseek/deepseek-v4.1-flash-fast", "deepseek/deepseek-v4.1-flash-1017", "unknown/deepseek-v4.1-flash"} {
		input.Aliases = []string{alias}
		_, err := compositeRouteFromInput(2, input)
		require.Error(t, err, alias)
	}
	official := CompositeRouteInput{PublicModel: "deepseek-v4.1-flash", MatchType: "exact", TargetPlatform: PlatformWorkBuddy, Aliases: []string{"deepseek-flash"}}
	officialRoute, err := compositeRouteFromInput(2, official)
	require.NoError(t, err)
	require.Equal(t, []string{"deepseek-flash"}, officialRoute.Aliases)
	require.False(t, compositeAliasMatches(CompositeModelRoute{PublicModel: "deepseek-v4.1-flash", MatchType: "exact", Aliases: []string{"deepseek-v4-flash"}}, "deepseek-v4-flash"))
	input.Aliases = route.Aliases
	input.MatchType = "prefix"
	_, err = compositeRouteFromInput(2, input)
	require.Error(t, err)
}

func TestCompositeDispatchHonorsRefreshedExclusions(t *testing.T) {
	route := aliasFixtureRoute()
	route.Targets[0].UpstreamModel = "provider-deployment"
	declared := route.Aliases[0]
	requested := strings.ToUpper(declared)
	resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route}})
	decision, err := resolver.Resolve(t.Context(), route.GroupID, requested, CompositeRouteEndpointResponses)
	require.NoError(t, err)
	require.Equal(t, requested, decision.RequestedAlias)
	ctx := WithCompositeRouteDecision(t.Context(), decision)
	ctx, plan := captureGatewayRequestPlan(ctx, GatewayRequestSpec{BillingGroupID: route.GroupID, Model: decision.UpstreamModel}, nil, nil, nil)
	require.Equal(t, "provider-deployment", plan.Snapshot().Model)
	decision.Route.Aliases[0] = "changed-after-admission"

	policy := identity.EffectiveKeyModels{Ceiling: []string{route.PublicModel, requested}}
	snapshot := ModelAccessSnapshot{
		ProjectKeyPlatform: PlatformComposite, RestrictedKey: true, KeyRestriction: &policy,
		KeyGroup: GroupModelAllowlist{Enabled: true, Models: []string{route.PublicModel, requested}},
	}
	require.True(t, snapshot.AllowsDispatchModel(ctx, route.PublicModel))
	require.True(t, snapshot.AllowsDispatchModel(ctx, requested))
	require.False(t, snapshot.AllowsDispatchModel(ctx, decision.UpstreamModel))
	for _, excluded := range []string{declared, requested, decision.UpstreamModel} {
		for _, rule := range []string{excluded, catalog.StableID(PlatformComposite, excluded)} {
			policy.Exclude = []string{rule}
			require.False(t, snapshot.AllowsDispatchModel(ctx, requested), rule)
		}
	}
	fallback := CompositeRouteTarget{TargetPlatform: PlatformOpenRouter, UpstreamModel: "another-deployment"}
	selected := WithCompositeTargetSelectionContext(ctx, fallback)
	for _, rule := range []string{fallback.UpstreamModel, catalog.StableID(PlatformComposite, fallback.UpstreamModel)} {
		policy.Exclude = []string{rule}
		require.True(t, snapshot.AllowsDispatchModel(ctx, requested))
		require.False(t, snapshot.AllowsDispatchModel(selected, requested), rule)
	}
	for _, wire := range []context.Context{
		withTPMWire(selected, []byte(`{"model":"mapped-deployment"}`), "/responses"),
		withTPMWire(selected, nil, "/v1beta/models/mapped-deployment:generateContent"),
		withNativeLaneModel(selected, &Account{ID: 23, Platform: PlatformGemini}, "mapped-deployment"),
	} {
		policy.Exclude = []string{catalog.StableID(PlatformComposite, "mapped-deployment")}
		require.True(t, snapshot.AllowsDispatchModel(selected, requested))
		require.False(t, snapshot.AllowsDispatchModel(wire, requested))
	}
	policy.Exclude = []string{requested + "-other"}
	require.True(t, snapshot.AllowsDispatchModel(ctx, requested))
	policy.Ceiling = []string{route.PublicModel}
	require.False(t, snapshot.AllowsDispatchModel(ctx, requested))
}

func TestCompositeAliasKeyExclusions(t *testing.T) {
	route := aliasFixtureRoute()
	alias := route.Aliases[0]
	upper := strings.ToUpper(alias)
	account := catalogEvidenceAccount(23, PlatformCommandCode, alias)
	account.GroupIDs = []int64{route.GroupID}
	group := Group{ID: route.GroupID, Platform: PlatformComposite}
	routes := &visiblePolicyRouteRepo{routes: []CompositeModelRoute{route}}
	resolver := NewCompositeRouteResolver(routes)
	gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: resolver}
	issued := &identity.KeyPolicy{Mode: "inherit", Platform: PlatformComposite, Actions: []string{"text.chat"}}
	for _, test := range []struct {
		name, excluded, requested string
		effective                 bool
		allowed                   bool
	}{
		{name: "legacy lower exclusion", excluded: alias, requested: upper},
		{name: "project lower exclusion", excluded: alias, requested: upper, effective: true},
		{name: "project upper exclusion", excluded: upper, requested: alias, effective: true},
		{name: "unrelated exclusion", excluded: alias + "-fast", requested: upper, effective: true, allowed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := ModelAccessSnapshot{ProjectKeyPlatform: PlatformComposite}
			if test.effective {
				snapshot.RestrictedKey = true
				snapshot.KeyRestriction = &identity.EffectiveKeyModels{Exclude: []string{test.excluded}}
			} else {
				snapshot.KeyExclude = []string{test.excluded}
			}
			ctx := withModelAccessSnapshot(t.Context(), snapshot)
			decision, err := resolver.Resolve(t.Context(), group.ID, test.requested, CompositeRouteEndpointChatCompletions)
			require.NoError(t, err)
			require.True(t, decision.Matched)
			require.Equal(t, test.requested, decision.RequestedAlias)
			routed := WithCompositeRouteDecision(ctx, decision)
			routed = WithCompositeTargetSelectionContext(routed, decision.Targets[1])
			auth := AllowsAuthenticatedKeyModels(routed, issued, "text.chat", []string{test.requested})
			binding := ResolveAccountModelBinding(routed, &account, test.requested, AccountModelBindingOptions{Endpoint: CompositeRouteEndpointChatCompletions})
			view, err := gateway.VisibleModels(ctx, &group.ID, PlatformComposite)
			require.NoError(t, err)
			metadata, err := gateway.visibleModelInputMetadata(ctx, &group.ID, PlatformComposite, test.requested)
			require.NoError(t, err)
			require.Equal(t, []string{route.PublicModel}, view.Models)
			assert.Equal(t, test.allowed, auth)
			assert.Equal(t, test.allowed, binding.Supported)
			assert.Equal(t, test.allowed, view.Aliases[alias] == route.PublicModel)
			assert.Equal(t, test.allowed, len(metadata) > 0)
		})
	}
}

func TestCompositeAliasDetailsRequireExecutableAliasRoute(t *testing.T) {
	route := aliasFixtureRoute()
	alias := route.Aliases[0]
	account := catalogEvidenceAccount(23, PlatformCommandCode, alias)
	account.GroupIDs = []int64{route.GroupID}
	group := Group{ID: route.GroupID, Platform: PlatformComposite}
	aliasRoute := route
	aliasRoute.Endpoint = CompositeRouteEndpointChatCompletions
	aliasRoute.Targets = route.Targets[:1]
	canonicalRoute := route
	canonicalRoute.ID++
	canonicalRoute.Endpoint = CompositeRouteEndpointResponses
	canonicalRoute.Aliases = nil
	canonicalRoute.Targets = route.Targets[1:]
	resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{canonicalRoute, aliasRoute}})
	gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: resolver}

	decision, err := resolver.Resolve(t.Context(), group.ID, alias, CompositeRouteEndpointChatCompletions)
	require.NoError(t, err)
	require.NotNil(t, decision.Route)
	require.Equal(t, aliasRoute.ID, decision.Route.ID)
	view, err := gateway.VisibleModels(t.Context(), &group.ID, PlatformComposite)
	require.NoError(t, err)
	require.Equal(t, []string{route.PublicModel}, view.Models)
	require.NotContains(t, view.Aliases, alias)
}

func TestCompositeAliasKeyExclusionsAtIngress(t *testing.T) {
	route := aliasFixtureRoute()
	route.Targets = []CompositeRouteTarget{{Enabled: true, TargetPlatform: PlatformOpenAI, UpstreamModel: "wire-fixture"}}
	alias := route.Aliases[0]
	upper := strings.ToUpper(alias)
	resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route}})
	issued := &identity.KeyPolicy{Mode: "inherit", Platform: PlatformComposite, Actions: []string{"text.chat"}}

	for _, tc := range []struct {
		name, excluded, requested string
		status                    int
	}{
		{"exact exclusion", alias, alias, http.StatusForbidden},
		{"lower exclusion", alias, upper, http.StatusNotFound},
		{"upper exclusion", upper, alias, http.StatusNotFound},
		{"declared alias stable ID", catalog.StableID(PlatformComposite, alias), upper, http.StatusNotFound},
		{"unrelated exclusion", alias + "-fast", upper, http.StatusNoContent},
		{"canonical remains accessible", alias, route.PublicModel, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := WithIssuedKeyPolicy(withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{
				ProjectKeyPlatform: PlatformComposite,
				KeyExclude:         []string{tc.excluded},
			}), issued)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				if !AllowsAuthenticatedKeyModels(c.Request.Context(), issued, "text.chat", []string{tc.requested}) {
					c.AbortWithStatus(http.StatusForbidden)
					return
				}
				c.Set("api_key", &APIKey{Group: &Group{ID: route.GroupID, Platform: PlatformComposite}})
			}, CompositeTargetPlatformMiddleware(resolver), GatewayActionRequirement)
			dispatched := false
			dispatch := NewGatewayActionDispatch(GatewayActionHandlers{"openai.chat": func(c *gin.Context) {
				dispatched = true
				model, ok := RequestedPublicModelFromContext(c.Request.Context())
				require.True(t, ok)
				require.Equal(t, route.PublicModel, model)
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, "wire-fixture", gjson.GetBytes(body, "model").String())
				c.Status(http.StatusNoContent)
			}})
			const path = "/v1/chat/completions"
			request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf("{\"model\":%q}", tc.requested))).WithContext(ctx)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.POST(path, dispatch.Handler("chat"))
			router.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, "adapter called=%t, body=%s", dispatched, response.Body)
			require.Equal(t, tc.status == http.StatusNoContent, dispatched)
			if tc.status == http.StatusNotFound {
				require.Contains(t, response.Body.String(), "model_not_found")
			}
		})
	}
}

func TestCompositeAliasDetailsFollowRouteSelection(t *testing.T) {
	route := aliasFixtureRoute()
	route.ID = 2
	route.Priority = 10
	alias := route.Aliases[0]
	other := route
	other.ID = 1
	other.Priority = 20
	other.PublicModel = strings.ToUpper(route.PublicModel)
	account := catalogEvidenceAccount(23, PlatformCommandCode, alias)
	account.GroupIDs = []int64{route.GroupID}
	group := Group{ID: route.GroupID, Platform: PlatformComposite}
	// Migration 344 prevents new shared aliases. The read path still uses
	// scheduler precedence if a route snapshot contains a collision.
	for _, routes := range [][]CompositeModelRoute{{route, other}, {other, route}} {
		resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: routes})
		gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: resolver}
		decision, err := resolver.Resolve(t.Context(), group.ID, alias, CompositeRouteEndpointChatCompletions)
		require.NoError(t, err)
		require.NotNil(t, decision.Route)
		require.Equal(t, route.ID, decision.Route.ID)

		view, err := gateway.VisibleModels(t.Context(), &group.ID, PlatformComposite)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{route.PublicModel, other.PublicModel}, view.Models)
		require.Equal(t, decision.PublicModel, view.Aliases[alias])
	}
}

func TestKeyExclusionsPreserveExactNamesAndStableIDs(t *testing.T) {
	const model = "Provider/Exact-Case"
	for _, platform := range []string{PlatformComposite, PlatformOpenAI} {
		t.Run(platform, func(t *testing.T) {
			issued := &identity.KeyPolicy{Mode: "inherit", Platform: platform, Actions: []string{"text.chat"}}
			id := catalog.StableID(platform, model)
			for _, test := range []struct {
				excluded string
				allowed  bool
			}{
				{strings.ToLower(model), true},
				{catalog.StableID(platform, strings.ToLower(model)), true},
				{"m_" + strings.ToUpper(id[2:]), true},
				{model, false},
				{id, false},
			} {
				ctx := withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{
					ProjectKeyPlatform: platform,
					KeyExclude:         []string{test.excluded},
				})
				require.Equal(t, test.allowed, visibleModelPolicyAllows(ctx, model), test.excluded)
				require.Equal(t, test.allowed, AllowsAuthenticatedKeyModels(ctx, issued, "text.chat", []string{model}), test.excluded)
			}
		})
	}
}

func TestCompositeAliasKeyExclusionStopsIngressFallback(t *testing.T) {
	route := aliasFixtureRoute()
	alias := route.Aliases[0]
	resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route}})
	for _, tc := range []struct {
		name, query string
		status      int
	}{
		{"lowercase alias", "?model=" + alias, http.StatusNotFound},
		{"uppercase alias", "?model=" + strings.ToUpper(alias), http.StatusNotFound},
		{"model-free fallback", "", http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("api_key", &APIKey{Group: &Group{ID: route.GroupID, Platform: PlatformComposite}})
			}, CompositeTargetPlatformMiddleware(resolver))
			dispatched := false
			dispatch := NewGatewayActionDispatch(GatewayActionHandlers{"grok.realtime": func(c *gin.Context) {
				dispatched = true
				c.Status(http.StatusNoContent)
			}})
			router.GET("/v1/realtime", dispatch.Handler("realtime"))
			ctx := withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{KeyExclude: []string{alias}})
			request := httptest.NewRequest(http.MethodGet, "/v1/realtime"+tc.query, nil).WithContext(ctx)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, "adapter called=%t, body=%s", dispatched, response.Body)
			require.Equal(t, tc.status == http.StatusNoContent, dispatched)
		})
	}
}

func TestCompositeAliasDetailCollision(t *testing.T) {
	route := aliasFixtureRoute()
	route.Targets = route.Targets[1:]
	alias := route.Aliases[0]
	upper := strings.ToUpper(alias)
	exact := route
	exact.ID, exact.PublicModel, exact.Aliases = 20, alias, nil
	group := Group{ID: route.GroupID, Platform: PlatformComposite}
	account := catalogEvidenceAccount(23, PlatformCommandCode, route.Targets[0].UpstreamModel)
	account.GroupIDs = []int64{group.ID}
	gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: []Account{account}}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route, exact}})}
	stable := func(name string) string { return catalog.StableID(group.Platform, name) }

	for _, tc := range []struct {
		name, detail         string
		grants, excluded     []string
		wantExact, wantAlias bool
	}{
		{name: "exact name wins", detail: alias, wantExact: true},
		{name: "uppercase alias", detail: upper, wantExact: true, wantAlias: true},
		{name: "mixed case alias", detail: "Deepseek/Deepseek-V4.1-Flash", wantExact: true, wantAlias: true},
		{name: "explicit uppercase grant", detail: upper, grants: []string{route.PublicModel, upper}, wantAlias: true},
		{name: "lowercase grant stays exact", detail: upper, grants: []string{route.PublicModel, alias}, wantExact: true},
		{name: "canonical grant alone", detail: upper, grants: []string{route.PublicModel}},
		{name: "alias grant alone", detail: upper, grants: []string{upper}},
		{name: "uppercase alias stable grant", detail: upper, grants: []string{route.PublicModel, stable(upper)}, wantAlias: true},
		{name: "lowercase alias stable grant stays exact", detail: upper, grants: []string{route.PublicModel, stable(alias)}, wantExact: true},
		{name: "stable hex case stays exact", detail: upper, grants: []string{route.PublicModel, "m_" + strings.ToUpper(stable(upper)[2:])}},
		{name: "uppercase exclusion keeps exact lowercase", detail: alias, grants: []string{route.PublicModel, alias}, excluded: []string{upper}, wantExact: true},
		{name: "native alias exclusion", detail: upper, grants: []string{route.PublicModel, upper, alias}, excluded: []string{alias}},
		{name: "declared alias stable exclusion", detail: upper, grants: []string{route.PublicModel, upper, alias}, excluded: []string{stable(alias)}},
		{name: "unrelated exclusion", detail: upper, grants: []string{route.PublicModel, upper, alias}, excluded: []string{alias + "-fast"}, wantExact: true, wantAlias: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{RestrictedKey: true, ProjectKeyPlatform: group.Platform, KeyRestriction: &identity.EffectiveKeyModels{Rule: tc.grants, Exclude: tc.excluded}})
			view, _, err := gateway.VisibleModelsWithMetadataForDetail(ctx, &group.ID, group.Platform, tc.detail)
			require.NoError(t, err)
			assert.Equal(t, tc.wantExact, len(view.Bindings[alias]) > 0)
			if tc.wantAlias {
				assert.Equal(t, route.PublicModel, view.Aliases[alias])
			} else {
				assert.Empty(t, view.Aliases[alias])
			}
		})
	}
}

func TestCompositeAliasDetailCollisionRequiresAliasBinding(t *testing.T) {
	route := aliasFixtureRoute()
	alias := route.Aliases[0]
	route.Endpoint = CompositeRouteEndpointChatCompletions
	route.Targets = route.Targets[:1]
	canonical := route
	canonical.ID, canonical.Endpoint, canonical.Aliases = 2, CompositeRouteEndpointResponses, nil
	canonical.Targets = aliasFixtureRoute().Targets[1:]
	exact := canonical
	exact.ID, exact.PublicModel, exact.Endpoint = 3, alias, CompositeRouteEndpointAny
	group := Group{ID: route.GroupID, Platform: PlatformComposite}
	account := catalogEvidenceAccount(23, PlatformCommandCode, canonical.Targets[0].UpstreamModel)
	account.GroupIDs = []int64{group.ID}
	aliasAccount := catalogEvidenceAccount(24, PlatformWorkBuddy, route.Targets[0].UpstreamModel)
	aliasAccount.GroupIDs = []int64{group.ID}
	for _, tc := range []struct {
		name      string
		accounts  []Account
		excluded  map[int64][]string
		wantAlias bool
	}{
		{name: "no account for alias endpoint", accounts: []Account{account}},
		{name: "alias account denied", accounts: []Account{account, aliasAccount}, excluded: map[int64][]string{aliasAccount.ID: {route.PublicModel}}},
		{name: "alias account allowed", accounts: []Account{account, aliasAccount}, wantAlias: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := &GatewayService{accountRepo: &visiblePolicyAccountRepo{accounts: tc.accounts}, groupRepo: &visiblePolicyGroupRepo{groups: []Group{group}}, compositeResolver: NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route, canonical, exact}})}
			ctx := withModelAccessSnapshot(t.Context(), ModelAccessSnapshot{AccountExcludes: tc.excluded})
			view, _, err := gateway.VisibleModelsWithMetadataForDetail(ctx, &group.ID, group.Platform, strings.ToUpper(alias))
			require.NoError(t, err)
			require.Contains(t, view.Models, route.PublicModel)
			require.Contains(t, view.Models, alias)
			if tc.wantAlias {
				require.Equal(t, route.PublicModel, view.Aliases[alias])
			} else {
				require.NotContains(t, view.Aliases, alias)
			}
		})
	}
}

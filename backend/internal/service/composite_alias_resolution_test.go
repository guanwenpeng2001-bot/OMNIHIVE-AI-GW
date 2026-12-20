package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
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

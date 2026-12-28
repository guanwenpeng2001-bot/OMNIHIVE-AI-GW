package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompositeTargetCandidatesUseSelectedConfiguration(t *testing.T) {
	for _, trunk := range []string{"gateway", "openai"} {
		for _, scenario := range []struct {
			name         string
			mapping      map[string]string
			excluded     bool
			schedulable  bool
			wantPosition int
		}{
			{"selected without metadata", map[string]string{"wire-first": "wire-first"}, false, true, 0},
			{"no selected model", nil, false, true, 1},
			{"different selected model", map[string]string{"unrelated": "unrelated"}, false, true, 1},
			{"excluded selected account", map[string]string{"wire-first": "wire-first"}, true, true, 1},
			{"unschedulable selected account", map[string]string{"wire-first": "wire-first"}, false, false, 1},
		} {
			t.Run(trunk+"/"+scenario.name, func(t *testing.T) {
				first := compositeOrderedTargetTestAccount(801, PlatformOpenAI, AccountTypeAPIKey)
				first.Credentials = map[string]any{"model_mapping": scenario.mapping}
				first.Schedulable = scenario.schedulable
				second := compositeOrderedTargetTestAccount(802, PlatformGrok, AccountTypeAPIKey)
				second.Credentials = map[string]any{"model_mapping": map[string]string{"wire-second": "wire-second"}}
				repo := &compositeOrderedTargetAccountRepo{byPlatform: map[string][]Account{PlatformOpenAI: {first}, PlatformGrok: {second}}}
				targets := []CompositeRouteTarget{
					{Position: 0, TargetPlatform: PlatformOpenAI, UpstreamModel: "wire-first", Enabled: true},
					{Position: 1, TargetPlatform: PlatformGrok, UpstreamModel: "wire-second", Enabled: true},
				}
				ctx := WithCompositeTargetAdvancement(WithCompositeRouteDecision(context.Background(), CompositeRouteDecision{Matched: true, PublicModel: "Exact.Public-Alias", TargetPlatform: PlatformOpenAI, UpstreamModel: "wire-first", Targets: targets}))
				if scenario.excluded {
					ctx = WithCompositeExcludedAccounts(ctx, map[int64]struct{}{801: {}})
				}
				groupID := int64(21)
				var target CompositeRouteTarget
				var ok bool
				var err error
				if trunk == "gateway" {
					target, ok, err = (&GatewayService{accountRepo: repo}).CompositeTargetForAttempt(ctx, &groupID)
				} else {
					target, ok, err = (&OpenAIGatewayService{accountRepo: repo}).CompositeTargetForAttempt(ctx, &groupID)
				}
				require.NoError(t, err)
				require.True(t, ok)
				require.Equal(t, scenario.wantPosition, target.Position)
				selected := WithCompositeTargetSelectionContext(ctx, target)
				model, _ := RequestedPublicModelFromContext(selected)
				require.Equal(t, "Exact.Public-Alias", model)
				platform, _ := ResolvedTargetPlatformFromContext(selected)
				require.Equal(t, target.TargetPlatform, platform)
				upstream, _ := ResolvedUpstreamModelFromContext(selected)
				require.Equal(t, target.UpstreamModel, upstream)

				// Exhaustion retains the last target and never invents a different model.
				exhausted := WithCompositeExcludedAccounts(ctx, map[int64]struct{}{801: {}, 802: {}})
				if trunk == "gateway" {
					target, ok, err = (&GatewayService{accountRepo: repo}).CompositeTargetForAttempt(exhausted, &groupID)
				} else {
					target, ok, err = (&OpenAIGatewayService{accountRepo: repo}).CompositeTargetForAttempt(exhausted, &groupID)
				}
				require.NoError(t, err)
				require.True(t, ok)
				require.Equal(t, targets[1], target)
			})
		}
	}
}

func TestCompositeTargetEmptyUpstreamDoesNotRetainPreviousModel(t *testing.T) {
	ctx := WithCompositeRouteDecision(context.Background(), CompositeRouteDecision{Matched: true, PublicModel: "Exact.Public-Alias", TargetPlatform: PlatformOpenAI, UpstreamModel: "old-wire"})
	ctx = WithCompositeTargetSelectionContext(ctx, CompositeRouteTarget{TargetPlatform: PlatformGrok})
	model, ok := ResolvedUpstreamModelFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, "Exact.Public-Alias", model)
}

func TestCompositeTargetChannelMappingFollowsAttemptPlatform(t *testing.T) {
	const publicModel = "gpt-fixture"
	group := int64(21)
	repo := &visiblePolicyChannelRepo{
		platforms: map[int64]string{group: PlatformComposite},
		channels: []Channel{{
			ID: 2, Status: StatusActive, GroupIDs: []int64{group},
			ModelMapping: map[string]map[string]string{
				PlatformOpenAI: {publicModel: "openai-wire", "wire-first": "stale-wire"},
				PlatformGrok:   {publicModel: "grok-wire"},
			},
		}},
	}
	channels := NewChannelService(repo, nil, nil, nil, nil)
	first := catalogEvidenceAccount(801, PlatformOpenAI, "openai-wire")
	first.Credentials["model_mapping"] = map[string]string{"openai-wire": "openai-wire"}
	second := catalogEvidenceAccount(802, PlatformGrok, "grok-wire")
	second.Credentials["model_mapping"] = map[string]string{"grok-wire": "grok-wire"}
	accounts := &compositeOrderedTargetAccountRepo{byPlatform: map[string][]Account{PlatformOpenAI: {first}, PlatformGrok: {second}}}
	gateway := &GatewayService{accountRepo: accounts, channelService: channels}
	openAI := &OpenAIGatewayService{accountRepo: accounts, channelService: channels}
	for _, tc := range []struct {
		name              string
		source            string
		firstModel        string
		single, wantLater bool
		wantModel         string
	}{
		{name: "empty first candidate uses its mapping", source: CompositeRouteSourceExplicit, wantModel: "openai-wire"},
		{name: "later empty target uses its platform and public name", source: CompositeRouteSourceExplicit, firstModel: "wire-first", wantLater: true, wantModel: "grok-wire"},
		{name: "detector fill allows configured mapping", source: CompositeRouteSourceDetector, firstModel: publicModel, single: true, wantModel: "openai-wire"},
		{name: "ownership fill allows configured mapping", source: CompositeRouteSourceAccount, firstModel: publicModel, single: true, wantModel: "openai-wire"},
		{name: "explicit same name retains precedence", source: CompositeRouteSourceExplicit, firstModel: publicModel, single: true, wantModel: publicModel},
	} {
		for _, trunk := range []struct {
			name         string
			selectTarget func(context.Context, *int64) (CompositeRouteTarget, bool, error)
		}{{"gateway", gateway.CompositeTargetForAttempt}, {"openai", openAI.CompositeTargetForAttempt}} {
			t.Run(tc.name+"/"+trunk.name, func(t *testing.T) {
				targets := []CompositeRouteTarget{{TargetPlatform: PlatformOpenAI, UpstreamModel: tc.firstModel, Enabled: true}}
				if !tc.single {
					targets = append(targets, CompositeRouteTarget{Position: 1, TargetPlatform: PlatformGrok, Enabled: true})
				}
				if tc.wantLater {
					targets = append(targets, CompositeRouteTarget{Position: 2, TargetPlatform: PlatformOpenAI, UpstreamModel: "unavailable-wire", Enabled: true})
				}
				inbound := tc.firstModel
				if inbound == "" {
					inbound = publicModel
				}
				ctx := WithCompositeRouteDecision(context.Background(), CompositeRouteDecision{
					Matched: true, Source: tc.source, GroupID: group, PublicModel: publicModel,
					TargetPlatform: PlatformOpenAI, UpstreamModel: inbound, Targets: targets,
				})
				ctx, _ = gateway.CaptureRequestPlan(ctx, GatewayRequestSpec{Model: inbound, BillingGroupID: group, Protocol: "responses"})
				mapping := channels.ResolveChannelMapping(ctx, group, inbound)
				ctx = WithOpenAIForwardModel(ctx, mapping.MappedModel, false)
				target, ok, err := trunk.selectTarget(WithCompositeTargetAdvancement(ctx), &group)
				require.NoError(t, err)
				require.True(t, ok)
				wantTarget := targets[0]
				if tc.wantLater {
					wantTarget = targets[1]
				}
				require.Equal(t, wantTarget, target)
				ctx = WithCompositeTargetSelectionContext(ctx, target)
				require.Equal(t, tc.wantModel, CompositeTargetForwardModel(ctx, &target, mapping, inbound))

				account := catalogEvidenceAccount(803, target.TargetPlatform, "account-wire")
				account.Credentials["model_mapping"] = map[string]any{tc.wantModel: "account-wire", "account-wire": "wrong-wire"}
				binding := ResolveAccountModelBinding(ctx, &account, inbound, AccountModelBindingOptions{})
				require.True(t, binding.Supported)
				require.Equal(t, publicModel, binding.PublicModel)
				require.Equal(t, "account-wire", binding.UpstreamModel)
				final := ResolveAccountModelBinding(ctx, &account, inbound, AccountModelBindingOptions{FinalModel: binding.UpstreamModel})
				require.True(t, final.Supported)
				require.Equal(t, "account-wire", final.UpstreamModel)
			})
		}
	}
}

//go:build integration

package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dbent "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/ent"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

func TestVendorCatalogChannelAndRoutesShareTransaction(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	workspace, err := domain.ResolveDefaultWorkspaceID(ctx, integrationDB)
	require.NoError(t, err)
	ctx = domain.WithWorkspaceScope(ctx, workspace)
	groups := NewGroupRepository(client, integrationDB)
	routes := NewCompositeModelRouteRepository(client)
	channels := &channelRepository{db: integrationDB}
	name := "vendor-sync-" + uuid.NewString()
	group := service.Group{Name: name, Platform: service.PlatformComposite, Status: service.StatusActive, RateMultiplier: 1, SubscriptionType: service.SubscriptionTypeStandard}
	require.NoError(t, groups.Create(ctx, &group))
	t.Cleanup(func() { _, _ = integrationDB.ExecContext(ctx, `DELETE FROM groups WHERE id = $1`, group.ID) })
	channel := service.Channel{Name: name, Status: service.StatusActive, GroupIDs: []int64{group.ID}, ModelPricing: []service.ChannelModelPricing{
		{Platform: service.PlatformDeepseek, Models: []string{"deepseek-*"}, BillingMode: service.BillingModeToken},
	}}
	require.NoError(t, channels.Create(ctx, &channel))
	t.Cleanup(func() { require.NoError(t, channels.Delete(ctx, channel.ID)) })

	tx, err := client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	txCtx := dbent.NewTxContext(ctx, tx)
	vendorGroup := service.Group{Name: name + "-vendor", Platform: service.PlatformComposite, Status: service.StatusActive, RateMultiplier: 1, SubscriptionType: service.SubscriptionTypeStandard}
	require.NoError(t, groups.Create(txCtx, &vendorGroup))
	read, err := groups.GetByIDLite(txCtx, vendorGroup.ID)
	require.NoError(t, err)
	require.Equal(t, vendorGroup.ID, read.ID)
	route := service.CompositeModelRoute{GroupID: vendorGroup.ID, PublicModel: "deepseek-flash", UpstreamModel: "deepseek-flash", TargetPlatform: service.PlatformDeepseek, MatchType: service.CompositeRouteMatchExact, Endpoint: service.CompositeRouteEndpointAny, Enabled: true}
	require.NoError(t, routes.Create(txCtx, &route))
	tariff, err := channels.ReadVendorCatalogChannel(txCtx, group.ID)
	require.NoError(t, err)
	require.Equal(t, channel.ID, tariff.ID)
	rate := 0.000001
	addedGroups, addedPrices, err := channels.AppendVendorCatalogChannel(txCtx, channel.ID, group.ID, []int64{vendorGroup.ID}, []service.VendorPricingCandidate{
		{Platform: service.PlatformDeepseek, Model: "deepseek-flash", InputPrice: &rate, OutputPrice: &rate},
		{Platform: service.PlatformOpenRouter, Model: "perplexity/sonar-pro", InputPrice: &rate, OutputPrice: &rate},
	})
	require.NoError(t, err)
	require.Equal(t, []int64{vendorGroup.ID}, addedGroups)
	require.Equal(t, 1, addedPrices)
	require.NoError(t, tx.Rollback())

	_, err = groups.GetByIDLite(ctx, vendorGroup.ID)
	require.ErrorIs(t, err, service.ErrGroupNotFound)
	modelRoutes, err := routes.ListByGroup(ctx, vendorGroup.ID, true)
	require.NoError(t, err)
	require.Empty(t, modelRoutes)
	persisted, err := channels.ReadVendorCatalogChannel(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{group.ID}, persisted.GroupIDs)
	require.Len(t, persisted.ModelPricing, 1)
	require.Equal(t, []string{"deepseek-*"}, persisted.ModelPricing[0].Models)
}

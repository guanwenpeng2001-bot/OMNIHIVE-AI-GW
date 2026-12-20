package repository

import (
	"context"
	"fmt"
	"strings"

	dbent "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/ent"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

func (r *channelRepository) ReadVendorCatalogChannel(ctx context.Context, aggregateID int64) (*service.Channel, error) {
	var reader sqlExecutor = r.db
	if tx := dbent.TxFromContext(ctx); tx != nil {
		reader = tx
	}
	rows, err := reader.QueryContext(ctx, `SELECT c.id FROM channels c JOIN channel_groups cg ON cg.channel_id = c.id
		WHERE cg.group_id = $1 AND c.status = 'active' AND `+workspacePredicate(ctx, "c.workspace_id"), aggregateID)
	if err != nil {
		return nil, err
	}
	channel := &service.Channel{}
	if !rows.Next() {
		rows.Close()
		return nil, rows.Err()
	}
	err = rows.Scan(&channel.ID)
	rows.Close()
	if err != nil {
		return nil, err
	}
	groupRows, err := reader.QueryContext(ctx, `SELECT group_id FROM channel_groups WHERE channel_id = $1`, channel.ID)
	if err != nil {
		return nil, err
	}
	for groupRows.Next() {
		var id int64
		if err := groupRows.Scan(&id); err != nil {
			groupRows.Close()
			return nil, err
		}
		channel.GroupIDs = append(channel.GroupIDs, id)
	}
	groupRows.Close()
	if err := groupRows.Err(); err != nil {
		return nil, err
	}
	prices, err := reader.QueryContext(ctx, `SELECT platform, item.name FROM channel_model_pricing p
		CROSS JOIN LATERAL jsonb_array_elements_text(p.models) AS item(name) WHERE p.channel_id = $1`, channel.ID)
	if err != nil {
		return nil, err
	}
	defer prices.Close()
	for prices.Next() {
		var platform, model string
		if err := prices.Scan(&platform, &model); err != nil {
			return nil, err
		}
		channel.ModelPricing = append(channel.ModelPricing, service.ChannelModelPricing{Platform: platform, Models: []string{model}})
	}
	return channel, prices.Err()
}

// AppendVendorCatalogChannel uses the same row lock as ChannelRepository.Update.
// Only new memberships and prices are inserted. The enclosing sync owns commit.
func (r *channelRepository) AppendVendorCatalogChannel(ctx context.Context, channelID, aggregateID int64, groupIDs []int64, pricing []service.VendorPricingCandidate) ([]int64, int, error) {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return nil, 0, fmt.Errorf("vendor catalog channel update requires a transaction")
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM channels WHERE id = $1 AND status = 'active' AND `+workspacePredicate(ctx, "workspace_id")+`
		AND EXISTS (SELECT 1 FROM channel_groups WHERE channel_id = $1 AND group_id = $2) FOR UPDATE`, channelID, aggregateID)
	if err != nil {
		return nil, 0, err
	}
	found := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	if !found {
		return nil, 0, service.ErrVendorCatalogSyncConflict
	}

	var bound []int64
	for _, id := range groupIDs {
		result, err := tx.ExecContext(ctx, `INSERT INTO channel_groups (channel_id, group_id)
			SELECT $1, id FROM groups WHERE id = $2 AND deleted_at IS NULL AND `+workspacePredicate(ctx, "workspace_id")+`
			ON CONFLICT (group_id) DO NOTHING`, channelID, id)
		if err != nil {
			return nil, 0, err
		}
		if count, _ := result.RowsAffected(); count > 0 {
			bound = append(bound, id)
		}
	}

	var added int
	for _, price := range pricing {
		model := strings.ToLower(strings.TrimSpace(price.Model))
		if strings.HasPrefix(model, "claude-") {
			model = strings.ReplaceAll(model, ".", "-")
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO channel_model_pricing
			(channel_id, platform, models, billing_mode, input_price, output_price, cache_read_price, cache_write_price)
			SELECT $1, $2::text, jsonb_build_array($3::text), 'token', $4, $5, $6, $7
			WHERE NOT EXISTS (
				SELECT 1 FROM channel_model_pricing p CROSS JOIN LATERAL jsonb_array_elements_text(p.models) AS item(name)
				WHERE p.channel_id = $1 AND p.platform = $2 AND (
					CASE WHEN lower(btrim(item.name)) LIKE 'claude-%' THEN replace(lower(btrim(item.name)), '.', '-') ELSE lower(btrim(item.name)) END = $8::text
					OR (right(btrim(item.name), 1) = '*' AND starts_with($8::text, lower(left(btrim(item.name), -1))))
				)
			)`, channelID, price.Platform, price.Model, price.InputPrice, price.OutputPrice, price.CacheReadPrice, price.CacheWritePrice, model)
		if err != nil {
			return nil, 0, err
		}
		if count, _ := result.RowsAffected(); count > 0 {
			added++
		}
	}
	if len(bound) > 0 || added > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE channels SET updated_at = NOW() WHERE id = $1`, channelID); err != nil {
			return nil, 0, err
		}
	}
	return bound, added, nil
}

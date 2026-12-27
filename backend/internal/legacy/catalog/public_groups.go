package legacy

import (
	"context"
	"sync"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

// Reuse only the immutable public group inventory. Viewer authorization,
// compatibility, pricing, and the final generation check run on every read.
type publicGroupKey struct {
	workspace, generation     int64
	registry, price, fallback string
}

type publicGroupCache struct {
	mu      sync.Mutex
	key     publicGroupKey
	until   time.Time
	groups  []service.PlazaGroup
	loading chan struct{}
}

func (s *Source) cachedPublicGroups(ctx context.Context, p catalog.Perspective, registry, price, fallback string, now time.Time) ([]service.PlazaGroup, error) {
	read := s.plaza.ListPublicCatalogGroups
	if s.prices != nil {
		read = s.plaza.ListPublicCatalogOffers
	}
	generation, tracked := service.CatalogReadGeneration(ctx)
	if !tracked || !p.Public() || p.KeyID != 0 || p.Project != 0 || p.Actor != 0 {
		return read(ctx)
	}
	key := publicGroupKey{p.Workspace, generation, registry, price, fallback}
	return s.publicGroups.load(ctx, key, now, read)
}

func (c *publicGroupCache) load(ctx context.Context, key publicGroupKey, now time.Time, read func(context.Context) ([]service.PlazaGroup, error)) ([]service.PlazaGroup, error) {
	for {
		c.mu.Lock()
		if c.key == key && now.Before(c.until) {
			groups := c.groups
			c.mu.Unlock()
			return groups, nil
		}
		if done := c.loading; done != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-done:
				continue
			}
		}
		c.loading = make(chan struct{})
		c.mu.Unlock()
		groups, err := read(ctx)
		c.mu.Lock()
		if err == nil {
			c.key, c.groups, c.until = key, groups, now.Add(30*time.Second)
		}
		close(c.loading)
		c.loading = nil
		c.mu.Unlock()
		return groups, err
	}
}

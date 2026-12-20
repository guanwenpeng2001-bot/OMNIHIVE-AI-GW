package legacy

import (
	"context"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestCatalogGroupCacheSeparatesWorkspaceGenerationAndPrices(t *testing.T) {
	var cache publicGroupCache
	reads := 0
	read := func(context.Context) ([]service.PlazaGroup, error) {
		reads++
		return []service.PlazaGroup{{ID: int64(reads)}}, nil
	}
	now := time.Now()
	check := func(k publicGroupKey, expected int64) {
		t.Helper()
		groups, err := cache.load(t.Context(), k, now, read)
		require.NoError(t, err)
		require.Equal(t, expected, groups[0].ID)
	}
	key := publicGroupKey{workspace: 1, generation: 2}
	check(key, 1)
	check(key, 1)
	key.generation++
	check(key, 2)
	key.workspace++
	check(key, 3)
	key.price = "updated"
	check(key, 4)
	now = now.Add(time.Minute)
	check(key, 5)
}

//go:build vendorcatalogsnapshot

package service

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// Run manually against a downloaded models.dev snapshot:
//
//	VENDOR_CATALOG_TEST_REGISTRY=/path/to/api.json go test -tags=vendorcatalogsnapshot \
//	  ./internal/service -run TestVendorCatalogSyncRegistrySnapshot -v
func TestVendorCatalogSyncRegistrySnapshot(t *testing.T) {
	path := os.Getenv("VENDOR_CATALOG_TEST_REGISTRY")
	require.NotEmpty(t, path, "VENDOR_CATALOG_TEST_REGISTRY must point to a downloaded models.dev snapshot")
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	var registry map[string]vendorModelsDevProvider
	require.NoError(t, json.Unmarshal(body, &registry))
	spec, err := LoadDefaultVendorCatalogSpec()
	require.NoError(t, err)
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{Spec: spec, Registry: registry})
	require.GreaterOrEqual(t, len(plan.AggregateGroup.Routes), 300)
	for _, warning := range plan.Warnings {
		t.Log(warning)
	}
	for _, group := range plan.VendorGroups {
		t.Logf("%s: %d public models", group.Slug, len(group.Routes))
	}
	t.Logf("aggregate: %d public models across %d vendors", len(plan.AggregateGroup.Routes), len(plan.VendorGroups))
}

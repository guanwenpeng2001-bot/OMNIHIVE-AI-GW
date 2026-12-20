//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlanVendorPlatformGroupsCreatesAndReusesChannelGroups(t *testing.T) {
	t.Parallel()

	reserved := map[string]bool{
		"omni-all":  true,
		"anthropic": true,
		"openai":    true,
		"deepseek":  true,
		"moonshot":  true,
		"xai":       true,
	}
	existing := []Group{
		{ID: 1, Name: "anthropic", Platform: PlatformComposite},
		{ID: 2, Name: "omni-all", Platform: PlatformComposite},
		{ID: 3, Name: "openai", Platform: PlatformComposite},
		{ID: 4, Name: "deepseek", Platform: PlatformComposite},
		{ID: 5, Name: "moonshot", Platform: PlatformComposite},
		{ID: 6, Name: "xai", Platform: PlatformComposite},
		{ID: 50, Name: "My WorkBuddy Pool", Platform: PlatformWorkBuddy},
		{ID: 51, Name: "Exclusive CC", Platform: PlatformCommandCode, IsExclusive: true},
	}
	parentID := int64(10)
	accounts := []Account{
		{ID: 1, Name: "Anthropic #1", Platform: PlatformAnthropic, GroupIDs: []int64{1, 2}},
		{ID: 2, Name: "OpenAI #1", Platform: PlatformOpenAI, GroupIDs: []int64{2, 3}},
		{ID: 3, Name: "DeepSeek #1", Platform: PlatformDeepseek, GroupIDs: []int64{2, 4}},
		{ID: 4, Name: "Kimi #1", Platform: PlatformKimi, GroupIDs: []int64{2, 5}},
		{ID: 5, Name: "Grok #1", Platform: PlatformGrok, GroupIDs: []int64{2, 6}},
		{ID: 6, Name: "CommandCode #1", Platform: PlatformCommandCode, GroupIDs: []int64{2}},
		{ID: 7, Name: "WorkBuddy #1", Platform: PlatformWorkBuddy, GroupIDs: []int64{2}},
		{ID: 8, Name: "Shadow", Platform: PlatformOpenAI, ParentAccountID: &parentID},
	}

	plans := planVendorPlatformGroups(accounts, existing, reserved)
	byPlat := make(map[string]VendorPlatformGroupPlan, len(plans))
	for _, p := range plans {
		byPlat[p.Platform] = p
	}

	require.Len(t, plans, 7)
	require.Equal(t, "Anthropic Direct", byPlat[PlatformAnthropic].Name)
	require.True(t, byPlat[PlatformAnthropic].CreateGroup)
	require.Equal(t, "OpenAI Direct", byPlat[PlatformOpenAI].Name)
	require.True(t, byPlat[PlatformOpenAI].AllowMessagesDispatch)
	require.Equal(t, "DeepSeek Direct", byPlat[PlatformDeepseek].Name)
	require.Equal(t, "Kimi", byPlat[PlatformKimi].Name)
	require.Equal(t, "Grok", byPlat[PlatformGrok].Name)
	require.True(t, byPlat[PlatformGrok].AllowImageGeneration)
	require.Equal(t, "Command Code", byPlat[PlatformCommandCode].Name)
	require.True(t, byPlat[PlatformCommandCode].CreateGroup, "exclusive group must not be reused as shared channel group")

	// Existing non-exclusive WorkBuddy group is reused idempotently.
	require.False(t, byPlat[PlatformWorkBuddy].CreateGroup)
	require.Equal(t, int64(50), byPlat[PlatformWorkBuddy].ExistingGroupID)
	require.Equal(t, "My WorkBuddy Pool", byPlat[PlatformWorkBuddy].Name)

	// Merge account bindings appends platform groups while retaining existing and composite additions.
	baseChanges := []VendorAccountBindingChange{
		{AccountID: 6, AccountName: "CommandCode #1", Platform: PlatformCommandCode, AddedGroups: []string{"deepseek"}, DesiredIDs: []int64{2, 4}},
	}
	merged := mergePlatformAccountBindings(
		accounts,
		baseChanges,
		map[string]int64{
			PlatformCommandCode: 100,
			PlatformWorkBuddy:   50,
		},
		map[int64]string{
			100: "Command Code",
			50:  "My WorkBuddy Pool",
		},
	)
	require.Len(t, merged, 2)
	require.Equal(t, int64(6), merged[0].AccountID)
	require.Equal(t, []int64{2, 4, 100}, merged[0].DesiredIDs)
	require.Equal(t, []string{"deepseek", "Command Code"}, merged[0].AddedGroups)
	require.Equal(t, int64(7), merged[1].AccountID)
	require.Equal(t, []int64{2, 50}, merged[1].DesiredIDs)
	require.Equal(t, []string{"My WorkBuddy Pool"}, merged[1].AddedGroups)

	// Re-running after bindings are applied yields 0 changes.
	accounts[5].GroupIDs = []int64{2, 4, 100}
	accounts[6].GroupIDs = []int64{2, 50}
	require.Empty(t, mergePlatformAccountBindings(accounts, nil, map[string]int64{PlatformCommandCode: 100, PlatformWorkBuddy: 50}, map[int64]string{100: "Command Code", 50: "My WorkBuddy Pool"}))
}

package service

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
)

// VendorPlatformGroupPlan describes one concrete channel-platform group managed
// alongside composite first-party vendor routing groups.
type VendorPlatformGroupPlan struct {
	Platform              string
	Name                  string
	Description           string
	AllowMessagesDispatch bool
	AllowImageGeneration  bool
	ExistingGroupID       int64
	CreateGroup           bool
}

// VendorPlatformGroupDiff summarizes a planned or applied channel-platform group.
type VendorPlatformGroupDiff struct {
	Platform    string `json:"platform"`
	Name        string `json:"name"`
	GroupID     int64  `json:"group_id,omitempty"`
	CreateGroup bool   `json:"create_group"`
}

var canonicalPlatformChannelLabels = map[string]string{
	PlatformAnthropic:   "Anthropic",
	PlatformOpenAI:      "OpenAI",
	PlatformGemini:      "Gemini",
	PlatformAntigravity: "Antigravity",
	PlatformGrok:        "Grok",
	PlatformKimi:        "Kimi",
	PlatformZhipu:       "Zhipu",
	PlatformDeepseek:    "DeepSeek",
	PlatformMiniMax:     "MiniMax",
	PlatformOpenCodeGo:  "OpenCode Go",
	PlatformCursor:      "Cursor",
	PlatformQianwen:     "Qianwen",
	PlatformCommandCode: "Command Code",
	PlatformVolcengine:  "Volcengine",
	PlatformQianfan:     "Qianfan",
	PlatformHunyuan:     "Hunyuan",
	PlatformMistral:     "Mistral",
	PlatformOpenRouter:  "OpenRouter",
	PlatformWorkBuddy:   "WorkBuddy",
	PlatformKilo:        "Kilo",
}

func platformChannelDisplayLabel(platform string) string {
	normalized := strings.ToLower(strings.TrimSpace(platform))
	if label, ok := canonicalPlatformChannelLabels[normalized]; ok {
		return label
	}
	if provider, ok := domain.LookupCompatibleProvider(normalized); ok && strings.TrimSpace(provider.Label) != "" {
		return strings.TrimSpace(provider.Label)
	}
	return normalized
}

func canonicalPlatformGroupName(platform string, reservedCompositeNames map[string]bool) string {
	label := platformChannelDisplayLabel(platform)
	if reservedCompositeNames[strings.ToLower(label)] {
		return label + " Direct"
	}
	return label
}

func uniquePlatformGroupName(base, platform string, takenNames map[string]bool) string {
	if !takenNames[strings.ToLower(base)] {
		return base
	}
	candidate := base + " Channel"
	if !takenNames[strings.ToLower(candidate)] {
		return candidate
	}
	return strings.ToLower(strings.TrimSpace(platform)) + "-channel"
}

// planVendorPlatformGroups plans one direct concrete-platform group for every
// upstream platform that has eligible non-shadow accounts (both first-party
// providers and third-party aggregators). Existing non-exclusive concrete groups
// for a platform are reused without renaming so sync stays idempotent.
func planVendorPlatformGroups(accounts []Account, existingGroups []Group, reservedCompositeNames map[string]bool) []VendorPlatformGroupPlan {
	platformSet := make(map[string]struct{})
	for i := range accounts {
		acc := &accounts[i]
		if acc.IsShadow() {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(acc.Platform))
		if plat == "" || !domain.IsConcretePlatform(plat) || domain.HostedAccountType(plat) != "" {
			continue
		}
		platformSet[plat] = struct{}{}
	}
	if len(platformSet) == 0 {
		return nil
	}

	platforms := make([]string, 0, len(platformSet))
	for plat := range platformSet {
		platforms = append(platforms, plat)
	}
	sort.Strings(platforms)

	takenNames := make(map[string]bool, len(existingGroups)+len(reservedCompositeNames))
	for name := range reservedCompositeNames {
		takenNames[strings.ToLower(strings.TrimSpace(name))] = true
	}
	existingByPlatform := make(map[string][]Group)
	for _, g := range existingGroups {
		takenNames[strings.ToLower(strings.TrimSpace(g.Name))] = true
		if g.Platform == PlatformComposite || g.AccountType != "" || g.IsExclusive {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(g.Platform))
		existingByPlatform[plat] = append(existingByPlatform[plat], g)
	}

	plans := make([]VendorPlatformGroupPlan, 0, len(platforms))
	for _, plat := range platforms {
		preferredName := canonicalPlatformGroupName(plat, reservedCompositeNames)
		if matches := existingByPlatform[plat]; len(matches) > 0 {
			chosen := matches[0]
			for _, m := range matches {
				if strings.EqualFold(strings.TrimSpace(m.Name), preferredName) {
					chosen = m
					break
				}
				if m.ID < chosen.ID {
					chosen = m
				}
			}
			plans = append(plans, VendorPlatformGroupPlan{
				Platform:              plat,
				Name:                  chosen.Name,
				Description:           chosen.Description,
				AllowMessagesDispatch: chosen.AllowMessagesDispatch,
				AllowImageGeneration:  chosen.AllowImageGeneration,
				ExistingGroupID:       chosen.ID,
				CreateGroup:           false,
			})
			continue
		}

		name := uniquePlatformGroupName(preferredName, plat, takenNames)
		takenNames[strings.ToLower(name)] = true
		label := platformChannelDisplayLabel(plat)
		plans = append(plans, VendorPlatformGroupPlan{
			Platform:              plat,
			Name:                  name,
			Description:           fmt.Sprintf("Direct channel group for %s accounts and models", label),
			AllowMessagesDispatch: plat == PlatformOpenAI,
			AllowImageGeneration:  defaultAllowImageGenerationForPlatform(plat),
			CreateGroup:           true,
		})
	}
	return plans
}

// mergePlatformAccountBindings appends each concrete platform's direct channel
// group to eligible non-shadow accounts of that platform while preserving all
// existing memberships and any planned composite vendor bindings.
func mergePlatformAccountBindings(
	accounts []Account,
	existingChanges []VendorAccountBindingChange,
	platformGroupIDs map[string]int64,
	platformGroupNames map[int64]string,
) []VendorAccountBindingChange {
	if len(platformGroupIDs) == 0 {
		return existingChanges
	}
	changeIdxByAccount := make(map[int64]int, len(existingChanges))
	merged := make([]VendorAccountBindingChange, len(existingChanges))
	for i, ch := range existingChanges {
		ch.AddedGroups = slices.Clone(ch.AddedGroups)
		ch.DesiredIDs = slices.Clone(ch.DesiredIDs)
		merged[i] = ch
		changeIdxByAccount[ch.AccountID] = i
	}

	for i := range accounts {
		acc := &accounts[i]
		if acc.IsShadow() {
			continue
		}
		plat := strings.ToLower(strings.TrimSpace(acc.Platform))
		gid, ok := platformGroupIDs[plat]
		if !ok || gid <= 0 {
			continue
		}
		if idx, exists := changeIdxByAccount[acc.ID]; exists {
			if !slices.Contains(merged[idx].DesiredIDs, gid) {
				merged[idx].DesiredIDs = append(merged[idx].DesiredIDs, gid)
				merged[idx].AddedGroups = append(merged[idx].AddedGroups, platformGroupNames[gid])
			}
			continue
		}
		if slices.Contains(acc.GroupIDs, gid) {
			continue
		}
		desired := append(slices.Clone(acc.GroupIDs), gid)
		merged = append(merged, VendorAccountBindingChange{
			AccountID:   acc.ID,
			AccountName: acc.Name,
			Platform:    acc.Platform,
			AddedGroups: []string{platformGroupNames[gid]},
			DesiredIDs:  desired,
		})
		changeIdxByAccount[acc.ID] = len(merged) - 1
	}

	sort.Slice(merged, func(i, j int) bool { return merged[i].AccountID < merged[j].AccountID })
	return merged
}

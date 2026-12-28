package cursor

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var ErrVariantUnavailable = errors.New("cursor: model variant unavailable")

// Nil flags preserve a model's default; explicit flags constrain selection.
type RunOptions struct {
	Effort string
	// MaxEffort is an operator ceiling on known variant levels, not a client preference.
	MaxEffort      string
	Thinking, Fast *bool
}
type runVariant struct {
	slug, family, effort string
	thinking, fast       bool
}

func NormalizeEffort(effort string) string {
	effort = strings.ToLower(strings.TrimSpace(effort))
	effort = strings.NewReplacer("-", "", "_", "").Replace(effort)
	if effort == "extrahigh" {
		return "xhigh"
	}
	for _, known := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if effort == known {
			return known
		}
	}
	return ""
}
func effortRank(effort string) int {
	for rank, known := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if effort == known {
			return rank
		}
	}
	return 3
}
func parseRunVariant(slug string) runVariant {
	variant := runVariant{slug: slug, family: strings.TrimPrefix(slug, "cursor-")}
	for {
		found := false
		for _, suffix := range []string{"extra-high", "thinking", "minimal", "medium", "xhigh", "high", "none", "fast", "low", "max"} {
			if !strings.HasSuffix(variant.family, "-"+suffix) {
				continue
			}
			variant.family = strings.TrimSuffix(variant.family, "-"+suffix)
			switch suffix {
			case "thinking":
				variant.thinking = true
			case "fast":
				variant.fast = true
			default:
				variant.effort = NormalizeEffort(suffix)
			}
			found = true
			break
		}
		if !found {
			return variant
		}
	}
}

// Exact legacy slugs pass through when no options are given. Picker IDs and
// aliases select medium effort, nearest available rank (ties prefer higher).
// Fast selects an explicit transport tier. Thinking suffixes are a selection
// dimension when the picker exposes them. Known Sonnet spellings require a
// thinking slug when explicitly enabled. Other models may reason without a
// thinking suffix (e.g. Composer and Grok).
func ResolveModelVariant(requested string, options RunOptions, catalog []AvailableModel) (string, error) {
	requested = strings.TrimSpace(requested)
	if options.Effort != "" && NormalizeEffort(options.Effort) == "" {
		return "", fmt.Errorf("cursor: unknown reasoning effort %q", options.Effort)
	}
	if len(catalog) == 0 {
		catalog = ProtocolVariantModels()
	}
	requestedVariant := parseRunVariant(requested)
	var inferred []string
	for _, model := range catalog {
		variants := modelRunSlugs(model)
		exact := slices.Contains(variants, requested)
		if !exact && requested != model.ID && requested != model.RunSlug && !slices.Contains(model.Aliases, requested) {
			// Look for a catalog-declared name or exact slug before inferring a suffix.
			family := requestedVariant.family
			if inferred == nil && family != requested &&
				(family == model.ID || slices.Contains(model.Aliases, family) ||
					slices.ContainsFunc(variants, func(slug string) bool { return family == parseRunVariant(slug).family })) {
				inferred = variants
			}
			continue
		}
		selection := options
		if exact && requested != model.ID {
			if options == (RunOptions{}) {
				return requested, nil
			}
			selection = optionsForRunSlug(options, requestedVariant, true)
		}
		if options.Thinking != nil && *options.Thinking && (exact || requested == model.ID || requested == model.RunSlug) {
			if siblings, known := knownSonnetPickerVariants(requestedVariant.family, catalog); known {
				selection = optionsForRunSlug(selection, requestedVariant, false)
				if len(siblings) > 0 {
					variants = siblings
				}
				return selectRunVariant(requested, selection, variants, true)
			}
		}
		slug, err := selectRunVariant(requested, selection, variants, false)
		if err != nil && exact && (options.Fast != nil || options.Thinking != nil || exceedsEffortCeiling(requestedVariant.effort, options.MaxEffort)) {
			// A picker can publish speed and effort variants on separate rows.
			siblings := splitPickerVariants(requestedVariant, options, catalog)
			fallback := optionsForRunSlug(options, requestedVariant, false)
			if fallback.Fast == nil {
				fallback.Fast = &requestedVariant.fast
			}
			return selectRunVariant(requested, fallback, siblings, true)
		}
		return slug, err
	}
	if variants, _ := knownSonnetPickerVariants(requestedVariant.family, catalog); len(variants) > 0 {
		return selectRunVariant(requested, optionsForRunSlug(options, requestedVariant, false), variants, true)
	}
	if inferred != nil {
		return selectRunVariant(requested, optionsForRunSlug(options, requestedVariant, false), inferred, false)
	}
	return "", fmt.Errorf("%w: unknown model %q", ErrVariantUnavailable, requested)
}

func modelRunSlugs(model AvailableModel) []string {
	if len(model.LegacySlugs) > 0 {
		return model.LegacySlugs
	}
	if model.RunSlug != "" {
		return []string{model.RunSlug}
	}
	return []string{model.ID}
}

func optionsForRunSlug(options RunOptions, variant runVariant, exact bool) RunOptions {
	if options.Effort == "" {
		options.Effort = variant.effort
	}
	if options.Fast == nil && (exact || variant.fast) {
		options.Fast = &variant.fast
	}
	if options.Thinking == nil && (exact || variant.thinking) {
		options.Thinking = &variant.thinking
	}
	return options
}

func knownSonnetPickerVariants(family string, catalog []AvailableModel) ([]string, bool) {
	for _, names := range sonnetPickerSpellings {
		if family != names.id && family != names.runStem {
			continue
		}
		// Match only Run slugs from the supplied catalog or its offline fallback.
		var variants []string
		for _, model := range catalog {
			for _, slug := range modelRunSlugs(model) {
				family := parseRunVariant(slug).family
				if family == names.id || family == names.runStem {
					variants = append(variants, slug)
				}
			}
		}
		return variants, true
	}
	return nil, false
}

func splitPickerVariants(requested runVariant, options RunOptions, catalog []AvailableModel) []string {
	var variants []string
	for _, model := range catalog {
		for _, slug := range modelRunSlugs(model) {
			variant := parseRunVariant(slug)
			if variant.family == requested.family && (requested.effort == "" || variant.effort != "") &&
				strings.HasPrefix(slug, "cursor-") == strings.HasPrefix(requested.slug, "cursor-") &&
				(options.Thinking != nil || variant.thinking == requested.thinking) {
				variants = append(variants, slug)
			}
		}
	}
	return variants
}

func exceedsEffortCeiling(effort, maxEffort string) bool {
	ceiling := NormalizeEffort(maxEffort)
	return ceiling != "" && effort != "" && effortRank(effort) > effortRank(ceiling)
}

func selectRunVariant(requested string, options RunOptions, variants []string, requireThinking bool) (string, error) {
	desired := NormalizeEffort(options.Effort)
	if desired == "" {
		desired = "medium"
	}
	best := ""
	bestScore := 10000
	bestRank := -1
	hasThinking := slices.ContainsFunc(variants, func(slug string) bool { return parseRunVariant(slug).thinking })
	for _, slug := range variants {
		variant := parseRunVariant(slug)
		// none is not a request for the nearest positive effort. An explicit
		// thinking dimension can identify an off variant independently of its
		// effort label. A suffix-free slug with no effort remains unknown and
		// must not become a capability-based routing prohibition.
		if desired == "none" || (options.Thinking != nil && !*options.Thinking) {
			if variant.thinking || (variant.effort != "" && variant.effort != "none" && !hasThinking) {
				continue
			}
		}
		if exceedsEffortCeiling(variant.effort, options.MaxEffort) {
			continue
		}
		if options.Fast != nil && variant.fast != *options.Fast {
			continue
		}
		if options.Thinking != nil && variant.thinking != *options.Thinking &&
			(hasThinking || requireThinking && *options.Thinking) {
			continue
		}
		rank := effortRank(variant.effort)
		distance := rank - effortRank(desired)
		if distance < 0 {
			distance = -distance
		}
		score := distance * 4
		if options.Fast == nil && variant.fast {
			score++
		}
		if options.Thinking == nil {
			preferredThinking := options.Effort != ""
			if variant.thinking != preferredThinking {
				score++
			}
		}
		if score < bestScore || score == bestScore && rank > bestRank {
			best = slug
			bestScore = score
			bestRank = rank
		}
	}
	if best == "" {
		return "", fmt.Errorf("%w: unsupported variant for model %q", ErrVariantUnavailable, requested)
	}
	return best, nil
}

// ModelReasoningLevels returns only effort values observed in picker variants.
// An empty result means unknown, not that the model cannot reason.
func ModelReasoningLevels(model AvailableModel) []string {
	seen := map[string]bool{}
	for _, slug := range model.LegacySlugs {
		if effort := parseRunVariant(slug).effort; effort != "" {
			seen[effort] = true
		}
	}
	var levels []string
	for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if seen[effort] {
			levels = append(levels, effort)
		}
	}
	return levels
}

// ResolvedModelEffort reports only the level encoded in the selected Run slug.
// An empty result is unknown; the caller must not invent an effective level.
func ResolvedModelEffort(slug string) string { return parseRunVariant(slug).effort }

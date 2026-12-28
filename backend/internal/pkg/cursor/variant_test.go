package cursor

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestResolveModelVariant(t *testing.T) {
	yes, no := true, false
	catalog := []AvailableModel{{ID: "picker", RunSlug: "server", Aliases: []string{"alias"}, LegacySlugs: []string{"family-low", "family-medium", "family-high", "family-extra-high", "family-medium-fast", "family-thinking-medium-fast", "family-high-thinking"}}}
	for _, test := range []struct {
		name, requested string
		options         RunOptions
		want            string
		failure         bool
	}{
		{name: "picker medium", requested: "picker", want: "family-medium"},
		{name: "alias", requested: "alias", options: RunOptions{Effort: "HIGH"}, want: "family-high-thinking"},
		{name: "server name", requested: "server", want: "family-medium"},
		{name: "legacy exact", requested: "family-low", want: "family-low"},
		{name: "normalize", requested: "picker", options: RunOptions{Effort: "extra_high"}, want: "family-extra-high"},
		{name: "nearest", requested: "picker", options: RunOptions{Effort: "max"}, want: "family-extra-high"},
		{name: "fast", requested: "picker", options: RunOptions{Fast: &yes, Thinking: &no}, want: "family-medium-fast"},
		{name: "thinking fast", requested: "alias", options: RunOptions{Fast: &yes, Thinking: &yes}, want: "family-thinking-medium-fast"},
		{name: "thinking suffix", requested: "picker", options: RunOptions{Effort: "high", Thinking: &yes}, want: "family-high-thinking"},
		{name: "synthetic suffix", requested: "picker-high", want: "family-high-thinking"},
		{name: "alias suffix", requested: "alias-high", want: "family-high-thinking"},
		{name: "legacy options preserve flags", requested: "family-medium-fast", options: RunOptions{Effort: "low"}, want: "family-medium-fast"},
		{name: "unknown model", requested: "no-model", failure: true},
		{name: "unknown effort", requested: "picker", options: RunOptions{Effort: "turbo"}, failure: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolveModelVariant(test.requested, test.options, catalog)
			if test.failure {
				require.Error(t, err)
				require.Empty(t, got)
			} else {
				require.NoError(t, err)
				require.Equal(t, test.want, got)
			}
		})
	}
	// Equal distance selects the higher tier, independent of catalog ordering.
	got, err := ResolveModel("picker", "medium", []AvailableModel{{ID: "picker", LegacySlugs: []string{"family-low", "family-high"}}})
	require.NoError(t, err)
	require.Equal(t, "family-high", got)
	_, err = ResolveModelVariant("picker", RunOptions{Fast: &yes}, []AvailableModel{{ID: "picker", RunSlug: "plain"}})
	require.Error(t, err)
	require.NotEmpty(t, ProtocolVariantModels())
	for _, model := range ProtocolVariantModels() {
		resolved, err := ResolveModel(model.ID, "", nil)
		require.NoError(t, err)
		require.NotEmpty(t, resolved)
		if model.ID != "default" {
			require.NotEqual(t, "default", resolved)
		}
	}
	_, err = ResolveModel("grok-4.6", "", []AvailableModel{{ID: "only-live"}})
	require.Error(t, err, "live picker is authoritative")
}

func TestResolveModelGrok47Fallback(t *testing.T) {
	slug, err := ResolveModel("grok-4.7", "xhigh", nil)
	require.NoError(t, err)
	require.Equal(t, "cursor-grok-4.7-xhigh", slug)
}

func TestReasoningModelsWithoutThinkingSuffix(t *testing.T) {
	enabled := true
	for _, test := range []struct {
		model AvailableModel
		want  string
	}{
		{AvailableModel{ID: "composer-2.5", LegacySlugs: []string{"composer-2.5-fast"}}, "composer-2.5-fast"},
		{AvailableModel{ID: "grok-4.7", LegacySlugs: []string{"cursor-grok-4.7-low", "cursor-grok-4.7-high", "cursor-grok-4.7-xhigh"}}, "cursor-grok-4.7-xhigh"},
	} {
		t.Run(test.model.ID, func(t *testing.T) {
			slug, err := ResolveModelVariant(test.model.ID, RunOptions{Thinking: &enabled, Effort: "max"}, []AvailableModel{test.model})
			require.NoError(t, err)
			require.Equal(t, test.want, slug)
		})
	}
	disabled := false
	_, err := ResolveModelVariant("explicit-thinking", RunOptions{Thinking: &disabled}, []AvailableModel{{ID: "explicit-thinking", LegacySlugs: []string{"family-high-thinking"}}})
	require.Error(t, err, "a known thinking-only variant cannot claim thinking was disabled")
}

func TestVariantSelectionRespectsOperatorCeiling(t *testing.T) {
	catalog := []AvailableModel{{ID: "picker", LegacySlugs: []string{"model-low", "model-high"}}}
	slug, err := ResolveModelVariant("picker", RunOptions{Effort: "medium", MaxEffort: "medium"}, catalog)
	require.NoError(t, err)
	require.Equal(t, "model-low", slug)
	require.Equal(t, "low", ResolvedModelEffort(slug))
	_, err = ResolveModelVariant("picker", RunOptions{Effort: "minimal", MaxEffort: "minimal"}, catalog)
	require.ErrorIs(t, err, ErrVariantUnavailable)
	slug, err = ResolveModelVariant("plain", RunOptions{Effort: "low", MaxEffort: "low"}, []AvailableModel{{ID: "plain", RunSlug: "plain"}})
	require.NoError(t, err)
	require.Empty(t, ResolvedModelEffort(slug), "unknown must remain unknown")
}

func TestDisabledThinkingDistinguishesKnownAndUnknownVariants(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name  string
		slugs []string
		want  string
	}{
		{"positive effort only", []string{"run-low", "run-high", "run-xhigh"}, ""},
		{"verified none", []string{"run-none", "run-low"}, "run-none"},
		{"unknown suffix free", []string{"composer-2.5-fast"}, "composer-2.5-fast"},
		{"known thinking switch", []string{"run-low", "run-low-thinking"}, "run-low"},
		{"thinking only", []string{"run-low-thinking"}, ""},
	} {
		for _, options := range []RunOptions{{Effort: "none"}, {Thinking: &off}, {Effort: "none", Thinking: &off}} {
			t.Run(tc.name, func(t *testing.T) {
				slug, err := ResolveModelVariant("picker", options, []AvailableModel{{ID: "picker", LegacySlugs: tc.slugs}})
				if tc.want == "" {
					require.ErrorIs(t, err, ErrVariantUnavailable)
					return
				}
				require.NoError(t, err)
				require.Equal(t, tc.want, slug)
				if tc.name == "unknown suffix free" {
					require.Empty(t, ResolvedModelEffort(slug))
				}
			})
		}
	}
}

func TestResolveSonnetSplitPickerOptions(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name, requested, want string
		options               RunOptions
		picker                []AvailableModel
	}{
		{
			name: "none suffix with positive effort only", requested: "claude-4.5-sonnet-none",
			picker: []AvailableModel{{ID: "claude-4.5-sonnet-low"}},
		},
		{
			name: "none option with positive effort only", requested: "claude-sonnet-4-5",
			options: RunOptions{Effort: "none"},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet-low"}},
		},
		{
			name: "thinking false with positive effort only", requested: "claude-sonnet-4-5",
			options: RunOptions{Thinking: &off},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet-low"}},
		},
		{
			name: "none and thinking false with positive effort only", requested: "claude-sonnet-4-5",
			options: RunOptions{Effort: "none", Thinking: &off},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet-low"}},
		},
		{
			name: "plain slug keeps unknown effort", requested: "claude-sonnet-4-5", want: "claude-4.5-sonnet",
			options: RunOptions{Effort: "none", Thinking: &off},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet"}},
		},
		{
			name: "observed thinking switch", requested: "claude-sonnet-4-5", want: "claude-4.5-sonnet-low",
			options: RunOptions{Effort: "none", Thinking: &off},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet-low"}, {ID: "claude-4.5-sonnet-low-thinking"}},
		},
		{
			name: "explicit thinking on exact root ID", requested: "claude-4.5-sonnet", want: "claude-4.5-sonnet-thinking",
			options: RunOptions{Thinking: &on},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet"}, {ID: "claude-4.5-sonnet-thinking"}},
		},
		{
			name: "explicit thinking on exact Run name", requested: "claude-4.5-sonnet", want: "claude-sonnet-4-5-thinking",
			options: RunOptions{Thinking: &on},
			picker:  []AvailableModel{{ID: "picker", RunSlug: "claude-4.5-sonnet"}, {ID: "claude-sonnet-4-5-thinking"}},
		},
		{
			name: "explicit thinking on short root ID", requested: "claude-sonnet-4", want: "claude-sonnet-4-thinking",
			options: RunOptions{Thinking: &on},
			picker:  []AvailableModel{{ID: "claude-sonnet-4"}, {ID: "claude-sonnet-4-thinking"}},
		},
		{
			name: "explicit thinking missing at exact root", requested: "claude-4.5-sonnet",
			options: RunOptions{Thinking: &on},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet"}, {ID: "claude-4.6-sonnet-thinking"}},
		},
		{
			name: "explicit thinking outside ceiling at exact root", requested: "claude-4.5-sonnet",
			options: RunOptions{Thinking: &on, MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet"}, {ID: "claude-4.5-sonnet-high-thinking"}},
		},
		{
			name: "explicit thinking requires selected speed", requested: "claude-4.5-sonnet",
			options: RunOptions{Thinking: &on, Fast: &off},
			picker:  []AvailableModel{{ID: "claude-4.5-sonnet"}, {ID: "claude-4.5-sonnet-thinking-fast"}},
		},
		{
			name: "exact Run name keeps an explicit fast option", requested: "claude-4.5-sonnet", want: "claude-4.5-sonnet-low-thinking-fast",
			options: RunOptions{Thinking: &on, Fast: &on, MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "picker", RunSlug: "claude-4.5-sonnet"}, {ID: "claude-4.5-sonnet-low-thinking-fast"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveModelVariant(tc.requested, tc.options, tc.picker)
			if tc.want == "" {
				require.ErrorIs(t, err, ErrVariantUnavailable)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveSplitPickerEffortCeiling(t *testing.T) {
	on := true
	for _, tc := range []struct {
		name, requested, want string
		options               RunOptions
		picker                []AvailableModel
	}{
		{
			name: "lower row first", requested: "gpt-5.5-high", want: "gpt-5.5-low",
			options: RunOptions{MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "gpt-5.5-low"}, {ID: "gpt-5.5-high"}},
		},
		{
			name: "exact row first", requested: "gpt-5.5-high", want: "gpt-5.5-low",
			options: RunOptions{MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "gpt-5.5-high"}, {ID: "gpt-5.5-low"}},
		},
		{
			name: "exact Run name under ceiling", requested: "gpt-5.5-high", want: "gpt-5.5-high",
			options: RunOptions{MaxEffort: "high"},
			picker:  []AvailableModel{{ID: "gpt-5.5-low"}, {ID: "gpt-5.5-high"}},
		},
		{
			name: "exact legacy slug over ceiling", requested: "gpt-5.5-high", want: "gpt-5.5-low",
			options: RunOptions{MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "lower", RunSlug: "gpt-5.5-low"}, {ID: "higher", LegacySlugs: []string{"gpt-5.5-high"}}},
		},
		{
			name: "explicit fast preserved", requested: "gpt-5.5-high", want: "gpt-5.5-low-fast",
			options: RunOptions{MaxEffort: "low", Fast: &on},
			picker:  []AvailableModel{{ID: "gpt-5.5-low"}, {ID: "gpt-5.5-high"}, {ID: "gpt-5.5-low-fast"}},
		},
		{
			name: "fast suffix cannot be dropped", requested: "gpt-5.5-high-fast",
			options: RunOptions{MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "gpt-5.5-high-fast"}, {ID: "gpt-5.5-low"}},
		},
		{
			name: "explicit thinking cannot be dropped", requested: "gpt-5.5-high",
			options: RunOptions{MaxEffort: "low", Thinking: &on},
			picker:  []AvailableModel{{ID: "gpt-5.5-high"}, {ID: "gpt-5.5-low"}},
		},
		{
			name: "other models and unknown effort are ineligible", requested: "gpt-5.5-high",
			options: RunOptions{MaxEffort: "low"},
			picker:  []AvailableModel{{ID: "gpt-5.5-high"}, {ID: "gpt-5.5"}, {ID: "gpt-5.6-sol-low"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveModelVariant(tc.requested, tc.options, tc.picker)
			if tc.want == "" {
				require.ErrorIs(t, err, ErrVariantUnavailable)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveSplitPickerExplicitVariant(t *testing.T) {
	on := true
	for _, tc := range []struct {
		name, requested, want string
		options               RunOptions
	}{
		{"Sonnet thinking", "claude-4.5-sonnet-low", "claude-4.5-sonnet-low-thinking", RunOptions{Thinking: &on}},
		{"GPT fast", "gpt-5.5-high", "gpt-5.5-high-fast", RunOptions{Fast: &on}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			regular := AvailableModel{ID: tc.requested}
			selected := AvailableModel{ID: tc.want}
			for _, rows := range [][]AvailableModel{{regular, selected}, {selected, regular}} {
				got, err := ResolveModelVariant(tc.requested, tc.options, rows)
				require.NoError(t, err)
				require.Equal(t, tc.want, got)
				got, err = ResolveModelVariant(tc.requested, RunOptions{}, rows)
				require.NoError(t, err)
				require.Equal(t, tc.requested, got)
			}
			_, err := ResolveModelVariant(tc.requested, tc.options, []AvailableModel{regular})
			require.ErrorIs(t, err, ErrVariantUnavailable)
		})
	}
}

func TestResolveProtocolDefaultSlugs(t *testing.T) {
	for _, tc := range []struct{ requested, want string }{
		{"gemini-3.7-flash", "gemini-3.7-flash-medium"},
		{"gpt-5.5", "gpt-5.5-medium"},
	} {
		t.Run(tc.requested, func(t *testing.T) {
			got, err := ResolveModelVariant(tc.requested, RunOptions{}, nil)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveSonnetPickerSpelling(t *testing.T) {
	yes, no := true, false
	picker := []AvailableModel{
		{ID: "newer", LegacySlugs: []string{"claude-4.6-sonnet-high-thinking"}},
		{ID: "legacy picker", LegacySlugs: []string{"claude-4.5-sonnet-low", "claude-4.5-sonnet-high-thinking", "claude-4.5-sonnet-high-thinking-fast"}},
	}
	for _, tc := range []struct {
		name, requested, want string
		options               RunOptions
	}{
		{name: "short with options", requested: "claude-sonnet-4-5", want: "claude-4.5-sonnet-high-thinking-fast", options: RunOptions{Thinking: &yes, Fast: &yes}},
		{name: "suffix with options", requested: "claude-sonnet-4-5-high-thinking", want: "claude-4.5-sonnet-high-thinking", options: RunOptions{Fast: &no}},
		{name: "effort ceiling", requested: "claude-sonnet-4-5", want: "claude-4.5-sonnet-low", options: RunOptions{MaxEffort: "low"}},
		{name: "incompatible ceiling", requested: "claude-sonnet-4-5", options: RunOptions{Thinking: &yes, MaxEffort: "low"}},
		{name: "exact legacy slug", requested: "claude-4.5-sonnet-high-thinking-fast", want: "claude-4.5-sonnet-high-thinking-fast"},
		{name: "different version", requested: "claude-sonnet-4"},
		{name: "unlisted dated model", requested: "claude-sonnet-4-5-20250929"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveModelVariant(tc.requested, tc.options, picker)
			if tc.want == "" {
				require.ErrorIs(t, err, ErrVariantUnavailable)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
	t.Run("legacy to short picker spelling", func(t *testing.T) {
		picker := []AvailableModel{{ID: "claude-sonnet-4", LegacySlugs: []string{"claude-sonnet-4", "claude-sonnet-4-thinking"}}}
		got, err := ResolveModelVariant("claude-4-sonnet-thinking", RunOptions{}, picker)
		require.NoError(t, err)
		require.Equal(t, "claude-sonnet-4-thinking", got)
	})
	t.Run("thinking stays required across picker spellings", func(t *testing.T) {
		picker := []AvailableModel{{ID: "claude-4-sonnet"}, {ID: "claude-sonnet-4-thinking"}}
		got, err := ResolveModelVariant("claude-4-sonnet-thinking", RunOptions{}, picker)
		require.NoError(t, err)
		require.Equal(t, "claude-sonnet-4-thinking", got)

		got, err = ResolveModelVariant("claude-4-sonnet-thinking", RunOptions{}, picker[:1])
		require.ErrorIs(t, err, ErrVariantUnavailable)
		require.Empty(t, got)
	})
	t.Run("picker alias takes precedence", func(t *testing.T) {
		picker := append([]AvailableModel{{ID: "first", RunSlug: "claude-4.5-sonnet"}}, AvailableModel{
			ID: "explicit", Aliases: []string{"claude-sonnet-4-5"}, LegacySlugs: []string{"claude-4.5-sonnet-low"},
		})
		got, err := ResolveModelVariant("claude-sonnet-4-5", RunOptions{}, picker)
		require.NoError(t, err)
		require.Equal(t, "claude-4.5-sonnet-low", got)
	})
}

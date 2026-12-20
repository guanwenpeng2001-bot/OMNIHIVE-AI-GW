package models

import (
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
)

// Collapse after filtering so the card represents an offer matching the query.
// The underlying snapshot retains every identity for detail, compare and quotes.
func collapseVendorModels(items []catalog.Detail) []catalog.Detail {
	type vendorModel struct{ vendor, model string }
	position := make(map[vendorModel]int, len(items))
	out := items[:0]
	for _, item := range items {
		m := item.Model
		if m.Vendor == "" || m.Vendor == "omnihive" {
			out = append(out, item)
			continue
		}
		key := vendorModel{m.Vendor, plazaModelKey(m)}
		if index, found := position[key]; found {
			if preferVendorCard(m, out[index].Model) {
				out[index] = item
			}
			continue
		}
		position[key] = len(out)
		out = append(out, item)
	}
	return out
}

// Reasoning levels are request options on these model families. Keep the
// individual wire names addressable in detail and quote APIs.
func plazaModelKey(m catalog.Summary) string {
	name := domain.PublicVendorModelKey(m.Model, m.Vendor)
	if m.Vendor == "anthropic" && (strings.HasPrefix(name, "claude-opus-") || strings.HasPrefix(name, "claude-sonnet-")) || m.Vendor == "google" && strings.HasPrefix(name, "gemini-") {
		for _, suffix := range []string{"-high", "-medium", "-low"} {
			if base, found := strings.CutSuffix(name, suffix); found {
				return base
			}
		}
	}
	return name
}

func preferVendorCard(a, b catalog.Summary) bool {
	live := func(m catalog.Summary) bool {
		return m.AvailabilityState == "live" || m.Availability != nil && m.Availability.State == "live"
	}
	if live(a) != live(b) {
		return live(a)
	}
	if a.Connected != nil && b.Connected != nil && *a.Connected != *b.Connected {
		return *a.Connected
	}
	base := func(m catalog.Summary) bool {
		return domain.PublicVendorModelKey(m.Model, m.Vendor) == plazaModelKey(m)
	}
	if base(a) != base(b) {
		return base(a)
	}
	native := func(m catalog.Summary) bool { return domain.PublicModelVendor("", m.Provider) == m.Vendor }
	if native(a) != native(b) {
		return native(a)
	}
	canonical := func(m catalog.Summary) bool {
		return strings.EqualFold(m.Model, domain.PublicVendorModelKey(m.Model, m.Vendor))
	}
	if canonical(a) != canonical(b) {
		return canonical(a)
	}
	if strings.Contains(a.Model, "/") != strings.Contains(b.Model, "/") {
		return !strings.Contains(a.Model, "/")
	}
	return a.ID < b.ID
}

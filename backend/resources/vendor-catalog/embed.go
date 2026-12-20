// Package vendorcatalog embeds the official first-party vendor table and
// supplemental model list used by the vendor catalog sync service.
package vendorcatalog

import _ "embed"

//go:embed vendors.json
var vendorsJSON []byte

// VendorsJSON returns an independent copy of the embedded vendor catalog definition.
func VendorsJSON() []byte {
	out := make([]byte, len(vendorsJSON))
	copy(out, vendorsJSON)
	return out
}

package requestmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/tidwall/gjson"
)

const maxConflictScanDepth = 256

// freeformJSONKeys are user-defined schema/payload containers whose child keys
// are not routing fields. Duplicate-looking names such as id/ID or model-like
// schema properties are legitimate inside these subtrees, so case-folded
// duplicate detection stops at their boundary.
var freeformJSONKeys = map[string]struct{}{
	"tools": {}, "functions": {}, "input_schema": {}, "output_schema": {},
	"parameters": {}, "properties": {}, "$defs": {}, "definitions": {},
	"schema": {}, "json_schema": {}, "patternproperties": {},
	"additionalproperties": {}, "arguments": {}, "metadata": {},
}

type conflictScanFrame struct {
	object      bool
	foldKeys    bool
	keys        map[string]struct{}
	expectKey   bool
	pendingFold bool
}

// ValidateJSON rejects ambiguous duplicate fields before any model rewrite or
// decoding can erase them. Comparison covers nested objects and arrays at any
// practical depth, case-insensitively (matching Go JSON struct binding), and
// after JSON escape decoding. Freeform schema/tool-argument subtrees are
// excluded because arbitrary user keys are legitimate there.
func ValidateJSON(body []byte) error {
	if !json.Valid(body) || !gjson.ParseBytes(body).IsObject() {
		return errors.New("invalid JSON request body")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	first, err := decoder.Token()
	if err != nil {
		return errors.New("invalid JSON request body")
	}
	if delim, ok := first.(json.Delim); !ok || delim != '{' {
		return errors.New("invalid JSON request body")
	}
	stack := []conflictScanFrame{{object: true, foldKeys: true, keys: make(map[string]struct{}), expectKey: true}}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(stack) == 0 {
			return errors.New("invalid JSON request body")
		}
		top := &stack[len(stack)-1]
		if delim, ok := token.(json.Delim); ok {
			switch delim {
			case '{':
				fold := top.foldKeys
				if top.object {
					if top.expectKey {
						return errors.New("invalid JSON request body")
					}
					fold = top.pendingFold
					top.expectKey = true
				}
				if len(stack) >= maxConflictScanDepth {
					return errors.New("JSON request body nesting is too deep")
				}
				stack = append(stack, conflictScanFrame{object: true, foldKeys: fold, keys: map[string]struct{}{}, expectKey: true})
			case '[':
				fold := top.foldKeys
				if top.object {
					if top.expectKey {
						return errors.New("invalid JSON request body")
					}
					fold = top.pendingFold
					top.expectKey = true
				}
				if len(stack) >= maxConflictScanDepth {
					return errors.New("JSON request body nesting is too deep")
				}
				stack = append(stack, conflictScanFrame{object: false, foldKeys: fold})
			case '}', ']':
				stack = stack[:len(stack)-1]
				if len(stack) > 0 {
					parent := &stack[len(stack)-1]
					if parent.object {
						parent.expectKey = true
					}
				}
			}
			continue
		}
		if top.object {
			if top.expectKey {
				key, ok := token.(string)
				if !ok {
					return errors.New("invalid JSON request body")
				}
				canonical := key
				if top.foldKeys {
					canonical = strings.ToLower(key)
					if _, exists := top.keys[canonical]; exists {
						return errors.New("duplicate JSON object field: " + key)
					}
					top.keys[canonical] = struct{}{}
				} else if _, exists := top.keys[key]; exists {
					return errors.New("duplicate JSON object field: " + key)
				} else {
					top.keys[key] = struct{}{}
				}
				_, freeform := freeformJSONKeys[strings.ToLower(key)]
				top.pendingFold = top.foldKeys && !freeform
				top.expectKey = false
				continue
			}
			top.expectKey = true
		}
	}
	return nil
}

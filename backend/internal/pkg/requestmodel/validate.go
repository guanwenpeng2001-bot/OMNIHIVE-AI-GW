package requestmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

const maxConflictScanDepth = 256

// routingConflictKeys are the fields whose duplicate/conflicting declarations
// can change routing or billing decisions. Other fields (for example event
// "type" or transport-only keys) retain their existing upstream pass-through
// behavior for compatibility.
var routingConflictKeys = map[string]struct{}{
	"model": {}, "session": {},
}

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

type conflictScanScope uint8

const (
	otherScope conflictScanScope = iota
	requestObject
	messagesArray
	messageObject
	contentArray
	contentBlock
	toolInput
)

func (scope conflictScanScope) child(key string, delim json.Delim) conflictScanScope {
	switch {
	case scope == requestObject && key == "messages" && delim == '[':
		return messagesArray
	case scope == messagesArray && delim == '{':
		return messageObject
	case scope == messageObject && key == "content" && delim == '[':
		return contentArray
	case scope == contentArray && delim == '{':
		return contentBlock
	case scope == contentBlock && key == "input", scope == toolInput:
		return toolInput
	default:
		return otherScope
	}
}

type conflictScanFrame struct {
	object   bool
	foldKeys bool
	keys     map[string]struct{}
	scope    conflictScanScope
}

func (frame *conflictScanFrame) duplicateRoutingKey(lowerKey string) bool {
	if _, sensitive := routingConflictKeys[lowerKey]; !sensitive {
		return false
	}
	if _, seen := frame.keys[lowerKey]; seen {
		return true
	}
	if frame.keys == nil {
		frame.keys = make(map[string]struct{})
	}
	frame.keys[lowerKey] = struct{}{}
	return false
}

// ValidateJSON rejects ambiguous routing fields before any model rewrite or
// decoding can erase them. Routing-sensitive duplicates (model/session) are
// detected across nested objects and arrays after JSON escape decoding.
// Freeform schema and tool-argument subtrees can contain arbitrary user keys.
func ValidateJSON(body []byte) error {
	if !json.Valid(body) {
		return errors.New("invalid JSON request body")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return errors.New("invalid JSON request body")
	}

	stack := []conflictScanFrame{{object: true, foldKeys: true, scope: requestObject}}
	// The type can follow input, so keep the first argument and routing conflicts in the block.
	var typeSeen, isToolUse bool
	var inputConflict, blockConflict string
	for len(stack) > 0 {
		token, err := decoder.Token()
		if err != nil {
			return errors.New("invalid JSON request body")
		}
		top := &stack[len(stack)-1]
		if token == json.Delim('}') || token == json.Delim(']') {
			if top.scope == contentBlock {
				if inputConflict != "" && !isToolUse {
					return errors.New("duplicate routing field: " + inputConflict)
				}
				if blockConflict != "" {
					return errors.New("duplicate routing field: " + blockConflict)
				}
				typeSeen, isToolUse, inputConflict = false, false, ""
			}
			stack = stack[:len(stack)-1]
			continue
		}

		key, fold := "", top.foldKeys
		if top.object {
			var ok bool
			key, ok = token.(string)
			if !ok {
				return errors.New("invalid JSON request body")
			}
			if fold {
				lowerKey := strings.ToLower(key)
				if top.duplicateRoutingKey(lowerKey) {
					switch {
					case top.scope == toolInput:
						if inputConflict == "" {
							inputConflict = key
						}
					case inputConflict == "":
						return errors.New("duplicate routing field: " + key)
					case blockConflict == "":
						blockConflict = key
					}
				}
				_, freeform := freeformJSONKeys[lowerKey]
				fold = !freeform
			}
			token, err = decoder.Token()
			if err != nil {
				return errors.New("invalid JSON request body")
			}
			if top.scope == contentBlock && strings.EqualFold(key, "type") {
				isToolUse = !typeSeen && key == "type" && token == "tool_use"
				typeSeen = true
			}
		}

		if delim, ok := token.(json.Delim); ok {
			if len(stack) >= maxConflictScanDepth {
				return errors.New("JSON request body nesting is too deep")
			}
			stack = append(stack, conflictScanFrame{
				object: delim == '{', foldKeys: fold, scope: top.scope.child(key, delim),
			})
		}
	}
	return nil
}

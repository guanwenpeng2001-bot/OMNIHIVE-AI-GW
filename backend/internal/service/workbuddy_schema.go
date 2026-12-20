package service

import (
	"math"
	"strings"
)

var (
	workBuddyValidSchemaTypes = map[string]struct{}{
		"string": {}, "number": {}, "integer": {}, "boolean": {},
		"object": {}, "array": {}, "null": {},
	}
	workBuddySubOneKeys = []string{
		"items", "additionalItems", "unevaluatedItems", "contains", "not",
		"if", "then", "else", "propertyNames", "additionalProperties", "unevaluatedProperties",
	}
	workBuddySubListKeys = []string{"anyOf", "oneOf", "allOf", "prefixItems"}
	workBuddySubMapKeys  = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
)

func normalizeWorkBuddyAssistantReasoning(m map[string]any) {
	if m["role"] != "assistant" {
		return
	}
	reasoning, _ := m["reasoning_content"].(string)
	if reasoning == "" {
		if details, ok := m["reasoning_details"].([]any); ok {
			var sb strings.Builder
			for _, raw := range details {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if text, ok := item["text"].(string); ok && text != "" {
					sb.WriteString(text)
				} else if summary, ok := item["summary"].(string); ok && summary != "" {
					sb.WriteString(summary)
				}
			}
			reasoning = sb.String()
		}
	}
	if reasoning != "" {
		if existing, _ := m["reasoning"].(string); existing == "" {
			m["reasoning"] = reasoning
		}
	}
	delete(m, "reasoning_content")
	delete(m, "reasoning_details")
}

// fitWorkBuddyToolSchemas normalizes tool JSON schemas into the conservative
// subset accepted by WorkBuddy upstream model validators (DeepSeek, Kimi, GLM).
func fitWorkBuddyToolSchemas(body map[string]any) {
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) == 0 {
		return
	}
	for _, rawTool := range tools {
		tool, ok := rawTool.(map[string]any)
		if !ok {
			continue
		}
		fn, ok := tool["function"].(map[string]any)
		if !ok {
			continue
		}
		params, ok := fn["parameters"].(map[string]any)
		if !ok {
			continue
		}
		workBuddyFitSchema(params, 0)
		workBuddyFitShape(params, 0)
		workBuddyObjectRoot(params, params, 0)
	}
}

func replaceWorkBuddyNulEscape(pattern string) string {
	if !strings.Contains(pattern, `\0`) {
		return pattern
	}
	var sb strings.Builder
	sb.Grow(len(pattern) + 8)
	for i := 0; i < len(pattern); {
		if pattern[i] == '\\' && i+1 < len(pattern) {
			next := pattern[i+1]
			if next == '\\' {
				sb.WriteString(`\\`)
				i += 2
				continue
			}
			if next == '0' && (i+2 >= len(pattern) || pattern[i+2] < '0' || pattern[i+2] > '9') {
				sb.WriteString(`\u0000`)
				i += 2
				continue
			}
		}
		sb.WriteByte(pattern[i])
		i++
	}
	return sb.String()
}

func workBuddyFitSchema(node any, depth int) {
	if node == nil || depth > 64 {
		return
	}
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			workBuddyFitSchema(item, depth+1)
		}
	case map[string]any:
		if pattern, ok := v["pattern"].(string); ok {
			if pattern == `^[^\uD800-\uDFFF]*$` {
				delete(v, "pattern")
			} else if updated := replaceWorkBuddyNulEscape(pattern); updated != pattern {
				v["pattern"] = updated
			}
		}
		if items, ok := v["items"].([]any); ok {
			schemas := make([]any, 0, len(items))
			for _, item := range items {
				if m, ok := item.(map[string]any); ok {
					schemas = append(schemas, m)
				}
			}
			switch len(schemas) {
			case 0:
				v["items"] = map[string]any{}
			case 1:
				v["items"] = schemas[0]
			default:
				v["items"] = map[string]any{"anyOf": schemas}
			}
			delete(v, "additionalItems")
		}
		for _, child := range v {
			workBuddyFitSchema(child, depth+1)
		}
	}
}

func workBuddySchemaValueType(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && math.Trunc(x) == x {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "string"
	}
}

func workBuddyFitEnum(s map[string]any) {
	rawEnum, exists := s["enum"]
	if !exists {
		return
	}
	vals, ok := rawEnum.([]any)
	if !ok || len(vals) == 0 {
		delete(s, "enum")
		return
	}
	var listed []string
	switch t := s["type"].(type) {
	case string:
		listed = []string{t}
	case []any:
		for _, item := range t {
			if str, ok := item.(string); ok {
				listed = append(listed, str)
			}
		}
	}
	nonNullCount := 0
	for _, t := range listed {
		if t != "null" {
			nonNullCount++
		}
	}
	if nonNullCount == 1 {
		return
	}
	byType := map[string][]any{}
	var order []string
	for _, v := range vals {
		t := workBuddySchemaValueType(v)
		if _, seen := byType[t]; !seen {
			order = append(order, t)
		}
		byType[t] = append(byType[t], v)
	}
	if ints, hasInt := byType["integer"]; hasInt {
		if nums, hasNum := byType["number"]; hasNum {
			byType["number"] = append(nums, ints...)
			delete(byType, "integer")
		}
	}
	_, hasNull := byType["null"]
	delete(byType, "null")
	if len(byType) <= 1 {
		var only string
		for k := range byType {
			only = k
		}
		if only == "" {
			s["type"] = "null"
		} else if hasNull {
			s["type"] = []any{only, "null"}
		} else {
			s["type"] = only
		}
		return
	}
	split := make([]any, 0, len(byType)+1)
	for _, k := range order {
		if k == "null" {
			continue
		}
		if vs, ok := byType[k]; ok {
			split = append(split, map[string]any{"type": k, "enum": vs})
		}
	}
	if hasNull {
		split = append(split, map[string]any{"type": "null"})
	}
	delete(s, "enum")
	delete(s, "type")
	if _, hasAnyOf := s["anyOf"].([]any); hasAnyOf {
		allOf, _ := s["allOf"].([]any)
		s["allOf"] = append(allOf, map[string]any{"anyOf": split})
	} else {
		s["anyOf"] = split
	}
}

func workBuddySubSchema(v any, key string) any {
	b, ok := v.(bool)
	if !ok || key == "additionalProperties" || key == "unevaluatedProperties" {
		return v
	}
	if b {
		return map[string]any{}
	}
	return map[string]any{"not": map[string]any{}}
}

func workBuddyFitShape(s map[string]any, depth int) {
	if s == nil || depth > 64 {
		return
	}
	if rawType, exists := s["type"]; exists {
		var rawList []any
		if arr, ok := rawType.([]any); ok {
			rawList = arr
		} else {
			rawList = []any{rawType}
		}
		seen := map[string]struct{}{}
		uniq := make([]string, 0, len(rawList))
		for _, item := range rawList {
			str, ok := item.(string)
			if !ok {
				continue
			}
			lower := strings.ToLower(str)
			if _, valid := workBuddyValidSchemaTypes[lower]; !valid {
				continue
			}
			if _, dup := seen[lower]; dup {
				continue
			}
			seen[lower] = struct{}{}
			uniq = append(uniq, lower)
		}
		switch len(uniq) {
		case 0:
			delete(s, "type")
		case 1:
			s["type"] = uniq[0]
		default:
			out := make([]any, len(uniq))
			for i, u := range uniq {
				out[i] = u
			}
			s["type"] = out
		}
	}
	if rawReq, exists := s["required"]; exists {
		arr, ok := rawReq.([]any)
		if !ok {
			delete(s, "required")
		} else {
			filtered := make([]any, 0, len(arr))
			for _, item := range arr {
				if str, ok := item.(string); ok {
					filtered = append(filtered, str)
				}
			}
			s["required"] = filtered
		}
	}
	workBuddyFitEnum(s)
	for _, k := range workBuddySubOneKeys {
		raw, exists := s[k]
		if !exists {
			continue
		}
		v := workBuddySubSchema(raw, k)
		s[k] = v
		if m, ok := v.(map[string]any); ok {
			workBuddyFitShape(m, depth+1)
		}
	}
	for _, k := range workBuddySubListKeys {
		arr, ok := s[k].([]any)
		if !ok {
			continue
		}
		for i, item := range arr {
			v := workBuddySubSchema(item, k)
			arr[i] = v
			if m, ok := v.(map[string]any); ok {
				workBuddyFitShape(m, depth+1)
			}
		}
	}
	for _, k := range workBuddySubMapKeys {
		m, ok := s[k].(map[string]any)
		if !ok {
			continue
		}
		for name, item := range m {
			v := workBuddySubSchema(item, k)
			m[name] = v
			if sub, ok := v.(map[string]any); ok {
				workBuddyFitShape(sub, depth+1)
			}
		}
	}
}

func workBuddyLocalRef(root, s map[string]any) map[string]any {
	ref, ok := s["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return s
	}
	var cur any = root
	for _, part := range strings.Split(ref[2:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return s
		}
		cur = m[part]
	}
	if target, ok := cur.(map[string]any); ok {
		return target
	}
	return s
}

func workBuddyObjectRoot(ps, root map[string]any, depth int) {
	if ps == nil || depth > 8 {
		return
	}
	var unions []string
	for _, k := range []string{"allOf", "anyOf", "oneOf"} {
		if _, ok := ps[k].([]any); ok {
			unions = append(unions, k)
		}
	}
	if ps["type"] == "object" && len(unions) == 0 {
		return
	}
	props, _ := ps["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	reqSet := map[string]struct{}{}
	var required []string
	addReq := func(raw any) {
		arr, ok := raw.([]any)
		if !ok {
			return
		}
		for _, item := range arr {
			if s, ok := item.(string); ok {
				if _, seen := reqSet[s]; !seen {
					reqSet[s] = struct{}{}
					required = append(required, s)
				}
			}
		}
	}
	addReq(ps["required"])
	if allOf, ok := ps["allOf"].([]any); ok {
		for _, item := range allOf {
			b, ok := item.(map[string]any)
			if !ok {
				continue
			}
			b = workBuddyLocalRef(root, b)
			if bProps, ok := b["properties"].(map[string]any); ok {
				for k, v := range bProps {
					if _, exists := props[k]; !exists {
						props[k] = v
					}
				}
			}
			addReq(b["required"])
		}
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		list, ok := ps[key].([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			b, ok := item.(map[string]any)
			if !ok {
				continue
			}
			b = workBuddyLocalRef(root, b)
			if b["type"] != "object" && b["properties"] == nil {
				continue
			}
			if bProps, ok := b["properties"].(map[string]any); ok {
				for k, v := range bProps {
					if _, exists := props[k]; !exists {
						props[k] = v
					}
				}
			}
		}
	}
	for _, k := range unions {
		delete(ps, k)
	}
	ps["type"] = "object"
	ps["properties"] = props
	var filteredReq []any
	for _, k := range required {
		if _, exists := props[k]; exists {
			filteredReq = append(filteredReq, k)
		}
	}
	if len(filteredReq) > 0 {
		ps["required"] = filteredReq
	} else {
		delete(ps, "required")
	}
}

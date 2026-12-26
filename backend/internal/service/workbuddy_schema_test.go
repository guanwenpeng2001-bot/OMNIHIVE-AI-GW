package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkBuddySchemaKeepsLiteralValues(t *testing.T) {
	const literal = `{"items":["sku-123"],"additionalItems":false,"pattern":"a\\0b"}`
	var schema map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{
		"type":"object",
		"properties":{
			"config":{"type":"object","default":`+literal+`,"enum":[`+literal+`],"const":`+literal+`},
			"pair":{"type":"array","items":[{"type":"integer"},{"type":"string"}],"additionalItems":false}
		},
		"dependencies":{
			"config":{"properties":{"pair":{"items":[{"type":"integer"}]}}},
			"pair":["config"]
		}
	}`), &schema))
	tool := map[string]any{"function": map[string]any{"parameters": schema}}
	fitWorkBuddyToolSchemas(map[string]any{"tools": []any{tool}})
	raw, err := json.Marshal(schema["properties"])
	require.NoError(t, err)
	require.JSONEq(t, `{
		"config":{"type":"object","default":`+literal+`,"enum":[`+literal+`],"const":`+literal+`},
		"pair":{"type":"array","items":{"anyOf":[{"type":"integer"},{"type":"string"}]}}
	}`, string(raw))
	dependencies, err := json.Marshal(schema["dependencies"])
	require.NoError(t, err)
	require.JSONEq(t, `{
		"config":{"properties":{"pair":{"items":{"type":"integer"}}}},
		"pair":["config"]
	}`, string(dependencies))
}

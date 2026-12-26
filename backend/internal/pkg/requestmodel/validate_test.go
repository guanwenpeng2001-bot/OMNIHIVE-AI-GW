package requestmodel

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateJSONRoutingFields(t *testing.T) {
	for _, body := range []string{
		`{"model":"allowed","model":"revoked"}`,
		`{"model":"allowed","model":"allowed"}`,
		`{"model":"allowed","MODEL":null}`,
		`{"model":"allowed","mo\u0064el":"revoked"}`,
		`{"model":"allowed","session":{"model":"a","model":"b"}}`,
		`{"session":{"model":"a"},"SESSION":{"model":"b"}}`,
		`[]`, `null`, `{"model":"a"} {"model":"b"}`,
	} {
		t.Run(body, func(t *testing.T) { require.Error(t, ValidateJSON([]byte(body))) })
	}
	for _, body := range []string{
		`{"model":"allowed"}`, `{"type":"response.create"}`,
		`{"session":{"model":"allowed"}}`,
		`{"model":"allowed","messages":[{"content":"model"}],"tools":[{"properties":{"model":{"type":"string"}}}]}`,
	} {
		t.Run(body, func(t *testing.T) { require.NoError(t, ValidateJSON([]byte(body))) })
	}
}

func TestValidateJSONNestedConflictsAndFreeform(t *testing.T) {
	for _, body := range []string{
		`{"messages":[{"model":"allowed","Model":"revoked"}]}`,
		`{"reasoning":{"session":{"model":"a","model":"b"}}}`,
		`{"input":[{"mo\u0064el":"allowed","model":"revoked"}]}`,
	} {
		t.Run("reject "+body, func(t *testing.T) { require.Error(t, ValidateJSON([]byte(body))) })
	}
	for _, body := range []string{
		`{"type":"response.create","type":"response.create"}`,
		`{"messages":[{"role":"user","content":"hi","role":"assistant"}]}`,
		`{"tools":[{"name":"x","properties":{"model":{"type":"string"},"Model":{"type":"string"}}}]}`,
		`{"tools":[{"name":"x","input_schema":{"properties":{"id":{"type":"string"},"ID":{"type":"string"}}}}]}`,
		`{"messages":[{"role":"user","content":"hi","metadata":{"id":1,"ID":2}}]}`,
		`{"input":[{"type":"function_call","arguments":{"id":1,"ID":2}}]}`,
	} {
		t.Run("allow "+body, func(t *testing.T) { require.NoError(t, ValidateJSON([]byte(body))) })
	}
}

func TestValidateJSONToolUseInput(t *testing.T) {
	const before = `{"model":"claude","messages":[{"role":"assistant","content":[{`
	const after = `}]}]}`

	t.Run("type before input", func(t *testing.T) {
		body := before + `"type":"tool_use","id":"tool-1","name":"save_record","input":{"model":"actual","Model":"display","session":1,"Session":2}` + after
		require.NoError(t, ValidateJSON([]byte(body)))
	})
	t.Run("type after input with escaped keys", func(t *testing.T) {
		body := before + `"type":"text","text":"Earlier block"},{"in\u0070ut":[{"model":"actual","Model":"display","session":1,"Session":2}],"id":"tool-1","name":"save_record","t\u0079pe":"tool_use"` + after
		require.NoError(t, ValidateJSON([]byte(body)))
	})

	cases := [...]struct {
		name string
		body string
		want string
	}{
		{"top-level input", `{"type":"tool_use","input":{"model":"a","Model":"b"}}`, "Model"},
		{"message input", `{"messages":[{"type":"tool_use","input":{"model":"a","Model":"b"}}]}`, "Model"},
		{"session input", `{"session":{"type":"tool_use","input":{"model":"a","Model":"b"}}}`, "Model"},
		{"text block input", before + `"input":{"session":1,"Session":2},"type":"text"` + after, "Session"},
		{"tool block sibling", before + `"input":{"model":"x","Model":"y"},"session":1,"Sessi\u006fn":2,"type":"tool_use"` + after, "Session"},
		{"duplicate type", before + `"type":"tool_use","input":{"model":"a","Model":"b"},"type":"tool_use"` + after, "Model"},
		{"conflicting type alias", before + `"T\u0059PE":"text","input":{"model":"a","Model":"b"},"type":"tool_use"` + after, "Model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.EqualError(t, ValidateJSON([]byte(tc.body)), "duplicate routing field: "+tc.want)
		})
	}
}

func TestValidateJSONToolUseInputDepth(t *testing.T) {
	body := func(arrays int) []byte {
		return []byte(`{"messages":[{"content":[{"type":"tool_use","input":` +
			strings.Repeat("[", arrays) + "0" + strings.Repeat("]", arrays) + `}]}]}`)
	}
	require.NoError(t, ValidateJSON(body(251)))
	require.EqualError(t, ValidateJSON(body(252)), "JSON request body nesting is too deep")
}

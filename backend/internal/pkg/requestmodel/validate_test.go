package requestmodel

import (
	"github.com/stretchr/testify/require"
	"testing"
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

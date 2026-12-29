//go:build unit

package service

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestCloneForBodyReusesParsedRangesForSameBytes(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), domain.PlatformAnthropic)
	require.NoError(t, err)
	parsed.OnUpstreamAccepted = func() {}

	clone, err := parsed.CloneForBody(parsed.Body.Bytes())
	require.NoError(t, err)
	require.Equal(t, parsed.Model, clone.Model)
	require.Equal(t, parsed.Stream, clone.Stream)
	require.Equal(t, string(parsed.MessagesRaw()), string(clone.MessagesRaw()))
	require.Nil(t, clone.OnUpstreamAccepted)
	require.NotNil(t, parsed.OnUpstreamAccepted)

	clone.Model = "rewritten"
	require.Equal(t, "claude-sonnet-4-5", parsed.Model)
	require.NoError(t, clone.ReplaceBody([]byte(`{"model":"claude-opus-4-5","messages":[{"role":"user","content":"next"}]}`)))
	require.Equal(t, "claude-opus-4-5", clone.Model)
	require.Equal(t, "claude-sonnet-4-5", parsed.Model)
	require.Equal(t, `[{"role":"user","content":"hello"}]`, string(parsed.MessagesRaw()))
}

func TestCloneForBodyReparsesDifferentBytes(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`)
	parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), domain.PlatformAnthropic)
	require.NoError(t, err)

	clone, err := parsed.CloneForBody([]byte(`{"model":"claude-haiku-4-5","messages":[{"role":"user","content":"other"}]}`))
	require.NoError(t, err)
	require.Equal(t, "claude-haiku-4-5", clone.Model)
	require.Equal(t, `[{"role":"user","content":"other"}]`, string(clone.MessagesRaw()))

	_, err = parsed.CloneForBody([]byte(`{"model":`))
	require.Error(t, err)
}

func TestReplaceBodySkipsRefreshWhenBytesUnchanged(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`)
	parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), domain.PlatformAnthropic)
	require.NoError(t, err)

	require.NoError(t, parsed.ReplaceBody(parsed.Body.Bytes()))
	require.Equal(t, "claude-sonnet-4-5", parsed.Model)
	require.Equal(t, `[{"role":"user","content":"hello"}]`, string(parsed.MessagesRaw()))

	require.NoError(t, parsed.ReplaceBody([]byte(`{"model":"claude-opus-4-5","messages":[{"role":"user","content":"changed"}]}`)))
	require.Equal(t, "claude-opus-4-5", parsed.Model)
	require.Equal(t, `[{"role":"user","content":"changed"}]`, string(parsed.MessagesRaw()))
}

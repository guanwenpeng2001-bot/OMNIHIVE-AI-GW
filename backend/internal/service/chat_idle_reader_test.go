package service

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChatIdleReaderDoesNotExtendUpstreamDeadline(t *testing.T) {
	body, writer := io.Pipe()
	defer writer.Close()
	reader := newUpstreamFrameReader(body, 65536, t.Context(), 300*time.Millisecond)
	defer reader.Close()
	idle := newChatIdleReader(reader, 10*time.Millisecond)
	defer idle.stop()
	count := 0
	require.False(t, idle.next(func() { count++ }))
	require.Positive(t, count)
	require.Error(t, reader.Err())
}

func TestChatIdleReaderSerializesFramesAndStopsOnDisconnect(t *testing.T) {
	body, writer := io.Pipe()
	defer writer.Close()
	reader := newUpstreamFrameReader(body, 65536, t.Context(), 3*time.Second)
	defer reader.Close()
	idle := newChatIdleReader(reader, 10*time.Millisecond)
	defer idle.stop()
	go func() { _, _ = io.WriteString(writer, "data: {\"text\":\"first\"}\n\ndata: {\"text\":\"second\"}\n\n") }()
	for _, word := range []string{"first", "second"} {
		require.True(t, idle.next(func() {}))
		require.Contains(t, reader.frame.Data, word)
	}
	require.False(t, idle.next(reader.Disconnected))
	require.Error(t, reader.Err())
}

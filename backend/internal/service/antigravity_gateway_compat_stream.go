package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/antigravity"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"github.com/tidwall/gjson"
)

type antigravityCompatStreamAdapter interface {
	Emit(*apicompat.AnthropicStreamEvent, *antigravityClientWriter)
	Finalize(*antigravityClientWriter, *ClaudeUsage)
	WriteError(*antigravityClientWriter, string)
}

type antigravityChatStreamAdapter struct {
	anthropicState *apicompat.AnthropicEventToResponsesState
	chatState      *apicompat.ResponsesEventToChatState
	failed         bool
}

func newAntigravityChatStreamAdapter(model string, includeUsage bool) *antigravityChatStreamAdapter {
	anthropicState := apicompat.NewAnthropicEventToResponsesState()
	anthropicState.Model = model
	chatState := apicompat.NewResponsesEventToChatState()
	chatState.Model = model
	chatState.IncludeUsage = includeUsage
	return &antigravityChatStreamAdapter{
		anthropicState: anthropicState,
		chatState:      chatState,
	}
}

func (a *antigravityChatStreamAdapter) Emit(event *apicompat.AnthropicStreamEvent, writer *antigravityClientWriter) {
	for _, responseEvent := range apicompat.AnthropicEventToResponsesEvents(event, a.anthropicState) {
		a.emitResponseEvent(&responseEvent, writer)
	}
}

// Gemini can report cache and thought tokens after the candidate finish reason.
func finalizeAntigravityResponse(state *apicompat.AnthropicEventToResponsesState, usage *ClaudeUsage) []apicompat.ResponsesStreamEvent {
	state.InputTokens = usage.InputTokens
	state.OutputTokens = usage.OutputTokens
	state.CacheReadInputTokens = usage.CacheReadInputTokens
	state.CacheCreationInputTokens = usage.CacheCreationInputTokens
	return apicompat.FinalizeAnthropicResponsesStream(state)
}

func (a *antigravityChatStreamAdapter) Finalize(writer *antigravityClientWriter, usage *ClaudeUsage) {
	if a.failed {
		return
	}
	for _, responseEvent := range finalizeAntigravityResponse(a.anthropicState, usage) {
		a.emitResponseEvent(&responseEvent, writer)
	}
	if a.failed {
		return
	}
	for _, chunk := range apicompat.FinalizeResponsesChatStream(a.chatState) {
		if data, err := apicompat.ChatChunkToSSE(chunk); err == nil {
			writer.Write([]byte(data))
		}
	}
	writer.Write([]byte("data: [DONE]\n\n"))
}

func (a *antigravityChatStreamAdapter) WriteError(writer *antigravityClientWriter, reason string) {
	writer.Fprintf("data: {\"error\":{\"message\":%q,\"type\":\"upstream_error\"}}\n\n", reason)
}

func (a *antigravityChatStreamAdapter) emitResponseEvent(event *apicompat.ResponsesStreamEvent, writer *antigravityClientWriter) {
	if apicompat.ResponsesStreamEventFailed(event) {
		a.failed = true
		a.chatState.Finalized = true
		a.WriteError(writer, responsesFailedChatMessage(event))
		return
	}
	for _, chunk := range apicompat.ResponsesEventToChatChunks(event, a.chatState) {
		if data, err := apicompat.ChatChunkToSSE(chunk); err == nil {
			writer.Write([]byte(data))
		}
	}
}

type antigravityResponsesStreamAdapter struct {
	anthropicState     *apicompat.AnthropicEventToResponsesState
	clientToolRestorer *apicompat.ResponsesClientToolStreamRestorer
}

func newAntigravityResponsesStreamAdapter(model string) *antigravityResponsesStreamAdapter {
	return newAntigravityResponsesStreamAdapterWithMapping(model, apicompat.ResponsesClientToolMapping{})
}

func newAntigravityResponsesStreamAdapterWithMapping(model string, mapping apicompat.ResponsesClientToolMapping) *antigravityResponsesStreamAdapter {
	state := apicompat.NewAnthropicEventToResponsesState()
	state.Model = model
	return &antigravityResponsesStreamAdapter{
		anthropicState:     state,
		clientToolRestorer: apicompat.NewResponsesClientToolStreamRestorer(mapping),
	}
}

func (a *antigravityResponsesStreamAdapter) Emit(event *apicompat.AnthropicStreamEvent, writer *antigravityClientWriter) {
	if a.anthropicState.CompletedSent {
		return
	}
	for _, responseEvent := range apicompat.AnthropicEventToResponsesEvents(event, a.anthropicState) {
		a.emitResponseEvent(responseEvent, writer)
	}
}

func (a *antigravityResponsesStreamAdapter) Finalize(writer *antigravityClientWriter, usage *ClaudeUsage) {
	for _, responseEvent := range finalizeAntigravityResponse(a.anthropicState, usage) {
		a.emitResponseEvent(responseEvent, writer)
	}
}

func (a *antigravityResponsesStreamAdapter) WriteError(writer *antigravityClientWriter, reason string) {
	state := a.anthropicState
	if state.CompletedSent {
		return
	}
	state.CompletedSent = true
	if state.ResponseID == "" {
		state.ResponseID = fmt.Sprintf("resp_err_%d", time.Now().UnixNano())
	}
	if state.Created == 0 {
		state.Created = time.Now().Unix()
	}
	event := apicompat.ResponsesStreamEvent{
		Type:           "response.failed",
		SequenceNumber: state.SequenceNumber,
		Response: &apicompat.ResponsesResponse{
			ID:        state.ResponseID,
			Object:    "response",
			CreatedAt: state.Created,
			Model:     state.Model,
			Status:    "failed",
			Output:    []apicompat.ResponsesOutput{},
			Error:     &apicompat.ResponsesError{Code: "server_error", Message: reason},
		},
	}
	state.SequenceNumber++
	a.emitResponseEvent(event, writer)
}

func (a *antigravityResponsesStreamAdapter) emitResponseEvent(event apicompat.ResponsesStreamEvent, writer *antigravityClientWriter) {
	if a.clientToolRestorer == nil {
		if data, err := apicompat.ResponsesEventToSSE(event); err == nil {
			writer.Write([]byte(data))
		}
		return
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	payloads, _, restoreErr := a.clientToolRestorer.RestoreEvent(payload)
	if restoreErr != nil {
		if data, sseErr := apicompat.ResponsesEventToSSE(event); sseErr == nil {
			writer.Write([]byte(data))
		}
		return
	}
	for _, restored := range payloads {
		eventType := gjson.GetBytes(restored, "type").String()
		writer.Write([]byte("event: "))
		writer.Write([]byte(eventType))
		writer.Write([]byte("\ndata: "))
		writer.Write(restored)
		writer.Write([]byte("\n\n"))
	}
}

type antigravityCompatScanEvent struct {
	line   string
	err    error
	weight int64
}

type antigravityCompatScanQueue struct {
	ch     <-chan antigravityCompatScanEvent
	budget *sseQueueBudget
}

func (q *antigravityCompatScanQueue) release(weight int64) {
	if q == nil {
		return
	}
	q.budget.release(weight)
}

type antigravityCompatStreamSession struct {
	processor      *antigravity.StreamingProcessor
	adapter        antigravityCompatStreamAdapter
	writer         *antigravityClientWriter
	ctx            *gin.Context
	pendingEvents  []apicompat.AnthropicStreamEvent
	firstTokenMs   *int
	startTime      time.Time
	meaningfulData bool
}

func newAntigravityCompatStreamSession(
	model string,
	startTime time.Time,
	adapter antigravityCompatStreamAdapter,
	writer *antigravityClientWriter,
) *antigravityCompatStreamSession {
	return &antigravityCompatStreamSession{
		processor: antigravity.NewStreamingProcessor(model),
		adapter:   adapter,
		writer:    writer,
		startTime: startTime,
	}
}

func (s *antigravityCompatStreamSession) consume(line string) {
	claudeEvents := s.processor.ProcessLine(strings.TrimRight(line, "\r\n"))
	if len(claudeEvents) == 0 {
		return
	}
	s.consumeClaudeEvents(claudeEvents)
}

func (s *antigravityCompatStreamSession) hasMeaningfulData() bool {
	return s.meaningfulData || s.processor.HasContent()
}

func (s *antigravityCompatStreamSession) finish() (*antigravityStreamResult, error) {
	finalEvents, usage := s.processor.Finish()
	s.consumeClaudeEvents(finalEvents)
	if !s.hasMeaningfulData() && !s.writer.Disconnected() && !s.emitTextlessTokenLimit(usage.OutputTokens) {
		return nil, s.noContentError()
	}
	finalUsage := antigravityStreamUsage(usage)
	s.adapter.Finalize(s.writer, finalUsage)
	return s.result(finalUsage, s.writer.Disconnected()), nil
}

func (s *antigravityCompatStreamSession) collectResult(clientDisconnect bool) *antigravityStreamResult {
	_, usage := s.processor.Finish()
	return s.result(antigravityStreamUsage(usage), clientDisconnect)
}

func (s *antigravityCompatStreamSession) result(usage *ClaudeUsage, clientDisconnect bool) *antigravityStreamResult {
	return &antigravityStreamResult{
		usage:            usage,
		firstTokenMs:     s.firstTokenMs,
		clientDisconnect: clientDisconnect,
		usageIncomplete:  !s.processor.HasFinishReason(),
	}
}

func (s *antigravityCompatStreamSession) consumeClaudeEvents(data []byte) {
	var eventType string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "event:"):
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			s.consumeClaudeData(eventType, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
}

func (s *antigravityCompatStreamSession) consumeClaudeData(eventType, payload string) {
	var event apicompat.AnthropicStreamEvent
	if json.Unmarshal([]byte(payload), &event) != nil {
		return
	}
	if event.Type == "" {
		event.Type = eventType
	}
	if event.Type == "message_stop" {
		return
	}
	s.emitOrBuffer(event)
}

func (s *antigravityCompatStreamSession) emitOrBuffer(event apicompat.AnthropicStreamEvent) {
	if s.meaningfulData {
		s.adapter.Emit(&event, s.writer)
		return
	}

	s.pendingEvents = append(s.pendingEvents, event)
	if !isMeaningfulAntigravityCompatEvent(&event) {
		return
	}

	s.meaningfulData = true
	ms := int(time.Since(s.startTime).Milliseconds())
	s.firstTokenMs = &ms
	s.emitPendingEvents()
}

func (s *antigravityCompatStreamSession) emitTextlessTokenLimit(outputTokens int) bool {
	if !s.processor.HasFinishReason() || outputTokens <= 0 {
		return false
	}
	for i := range s.pendingEvents {
		event := &s.pendingEvents[i]
		if event.Type != "message_delta" {
			continue
		}
		if event.Delta == nil || event.Delta.StopReason != "max_tokens" {
			return false
		}

		s.adapter.Emit(&s.pendingEvents[0], s.writer)
		s.adapter.Emit(event, s.writer)
		s.pendingEvents = nil
		return true
	}
	return false
}

func (s *antigravityCompatStreamSession) emitPendingEvents() {
	for i := range s.pendingEvents {
		s.adapter.Emit(&s.pendingEvents[i], s.writer)
	}
	s.pendingEvents = nil
}

func isMeaningfulAntigravityCompatEvent(event *apicompat.AnthropicStreamEvent) bool {
	if event == nil {
		return false
	}
	if event.ContentBlock != nil {
		block := event.ContentBlock
		return block.Type == "tool_use" ||
			block.Text != "" ||
			block.Thinking != "" ||
			block.Source != nil
	}
	if event.Delta != nil {
		delta := event.Delta
		return delta.Text != "" ||
			delta.PartialJSON != "" ||
			delta.Thinking != ""
	}
	return false
}

func antigravityStreamUsage(src *antigravity.ClaudeUsage) *ClaudeUsage {
	return &ClaudeUsage{
		InputTokens:              src.InputTokens,
		OutputTokens:             src.OutputTokens,
		CacheCreationInputTokens: src.CacheCreationInputTokens,
		CacheReadInputTokens:     src.CacheReadInputTokens,
		ImageOutputTokens:        src.ImageOutputTokens,
	}
}

func (s *AntigravityGatewayService) handleAntigravityCompatStream(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	adapter antigravityCompatStreamAdapter,
	prefix string,
) (*antigravityStreamResult, error) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming not supported")
	}

	writer := newAntigravityClientWriter(c.Writer, flusher, prefix)
	writer.beforeFirstWrite = func() {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
	}
	session := newAntigravityCompatStreamSession(originalModel, startTime, adapter, writer)
	session.ctx = c
	events, stopScanner, maxLineSize := s.startAntigravityCompatScanner(c.Request.Context(), resp.Body)
	defer stopScanner()

	timeout := s.antigravityCompatStreamTimeout()
	timeoutTimer, timeoutCh := newAntigravityCompatTimer(timeout)
	if timeoutTimer != nil {
		defer timeoutTimer.Stop()
	}
	keepaliveTicker, keepaliveCh, _ := s.newAntigravityCompatKeepaliveTicker()
	if keepaliveTicker != nil {
		defer keepaliveTicker.Stop()
	}

	defer func() { _ = resp.Body.Close() }()
	var pendingEventWeight int64
	for {
		if pendingEventWeight > 0 {
			events.release(pendingEventWeight)
			pendingEventWeight = 0
		}
		if writer.Disconnected() || c.Request.Context().Err() != nil {
			return session.collectResult(true), nil
		}
		select {
		case <-c.Request.Context().Done():
			return session.collectResult(true), nil
		case event, open := <-events.ch:
			if event.weight > 0 {
				pendingEventWeight = event.weight
			}
			if (!open || event.err != nil) && session.processor.HasFinishReason() {
				return session.finish()
			}
			if !open {
				if !session.hasMeaningfulData() {
					return nil, session.noContentError()
				}
				writeAntigravityCompatStreamError(c, adapter, writer, "incomplete_stream")
				return session.collectResult(false), io.ErrUnexpectedEOF
			}
			if event.err != nil {
				return s.handleAntigravityCompatReadError(c, session, event.err, maxLineSize, prefix)
			}
			resetAntigravityCompatTimer(timeoutTimer, timeout)
			s.observeAntigravityGeminiSSELine(c, event.line)
			session.consume(event.line)

		case <-timeoutCh:
			if writer.Disconnected() {
				return session.collectResult(true), nil
			}
			if session.processor.HasFinishReason() {
				return session.finish()
			}
			if !session.hasMeaningfulData() {
				return nil, session.noContentError()
			}
			logger.LegacyPrintf("service.antigravity_gateway", "Stream data interval timeout (%s)", prefix)
			writeAntigravityCompatStreamError(c, adapter, writer, "stream_timeout")
			return session.collectResult(false), fmt.Errorf("stream data interval timeout")

		case <-keepaliveCh:
			if session.hasMeaningfulData() && !writer.Disconnected() {
				writer.Write([]byte(": ping\n\n"))
			}
		}
	}
}

func (s *AntigravityGatewayService) startAntigravityCompatScanner(
	ctx context.Context,
	body io.Reader,
) (*antigravityCompatScanQueue, func(), int) {
	maxLineSize := defaultMaxLineSize
	if s.settingService != nil && s.settingService.cfg != nil && s.settingService.cfg.Gateway.MaxLineSize > 0 {
		maxLineSize = s.settingService.cfg.Gateway.MaxLineSize
	}
	scanner := bufio.NewScanner(body)
	scanBuf := getSSEScannerBuf64K()
	scanner.Buffer(scanBuf[:0], maxLineSize)

	events := make(chan antigravityCompatScanEvent, 16)
	queueBudget := newSSEQueueBudget(defaultSSEQueueBudgetBytes)
	done := make(chan struct{})
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		defer putSSEScannerBuf64K(scanBuf)
		defer close(events)
		send := func(event antigravityCompatScanEvent) bool {
			weight, ok := reserveSSEQueuedEvent(ctx, queueBudget, done, event.line, event.err != nil)
			if !ok {
				return false
			}
			event.weight = weight
			select {
			case events <- event:
				return true
			case <-done:
				queueBudget.release(weight)
				return false
			}
		}
		for scanner.Scan() {
			line := scanner.Text()
			if data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok && strings.TrimSpace(data) == "[DONE]" {
				return
			}
			if !send(antigravityCompatScanEvent{line: line}) {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			send(antigravityCompatScanEvent{err: err})
		}
	}()
	return &antigravityCompatScanQueue{ch: events, budget: queueBudget}, func() { close(done) }, maxLineSize
}

func (s *AntigravityGatewayService) antigravityCompatStreamTimeout() time.Duration {
	if s.settingService == nil || s.settingService.cfg == nil {
		return 0
	}
	return time.Duration(s.settingService.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
}

func (s *AntigravityGatewayService) newAntigravityCompatKeepaliveTicker() (*time.Ticker, <-chan time.Time, time.Duration) {
	if s.settingService == nil || s.settingService.cfg == nil {
		return nil, nil, 0
	}
	interval := time.Duration(s.settingService.cfg.Gateway.StreamKeepaliveInterval) * time.Second
	if interval <= 0 {
		return nil, nil, 0
	}
	ticker := time.NewTicker(interval)
	return ticker, ticker.C, interval
}

func newAntigravityCompatTimer(timeout time.Duration) (*time.Timer, <-chan time.Time) {
	if timeout <= 0 {
		return nil, nil
	}
	timer := time.NewTimer(timeout)
	return timer, timer.C
}

func resetAntigravityCompatTimer(timer *time.Timer, timeout time.Duration) {
	if timer == nil {
		return
	}
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(timeout)
}

func (s *AntigravityGatewayService) handleAntigravityCompatReadError(
	c *gin.Context,
	session *antigravityCompatStreamSession,
	err error,
	maxLineSize int,
	prefix string,
) (*antigravityStreamResult, error) {
	if !session.hasMeaningfulData() && !session.writer.Disconnected() {
		return nil, session.noContentError()
	}
	if disconnect, handled := handleStreamReadError(err, session.writer.Disconnected(), prefix); handled {
		return session.collectResult(disconnect), nil
	}
	if errors.Is(err, bufio.ErrTooLong) {
		logger.LegacyPrintf("service.antigravity_gateway", "SSE line too long (%s): max_size=%d error=%v", prefix, maxLineSize, err)
		writeAntigravityCompatStreamError(c, session.adapter, session.writer, "response_too_large")
		return session.collectResult(false), err
	}
	writeAntigravityCompatStreamError(c, session.adapter, session.writer, "stream_read_error")
	return session.collectResult(false), fmt.Errorf("stream read error: %w", err)
}

func writeAntigravityCompatStreamError(
	c *gin.Context,
	adapter antigravityCompatStreamAdapter,
	writer *antigravityClientWriter,
	reason string,
) {
	adapter.WriteError(writer, reason)
	if _, responses := adapter.(*antigravityResponsesStreamAdapter); responses {
		c.Set(apicompat.ResponsesTerminalSentKey, true)
	}
	MarkResponseCommitted(c)
}

var errAntigravityCommittedNoContent = errors.New("antigravity committed stream ended without content")

// noContentError classifies a stream that produced no meaningful content. When
// this session already emitted protocol frames the response cannot be replaced,
// so a terminal stream error is written and the committed sentinel is returned;
// otherwise the attempt is still replaceable and fails over.
func (s *antigravityCompatStreamSession) noContentError() error {
	if s.writer.Written() {
		if s.ctx != nil {
			writeAntigravityCompatStreamError(s.ctx, s.adapter, s.writer, "empty_stream")
		} else {
			s.adapter.WriteError(s.writer, "empty_stream")
		}
		return antigravityCompatCommittedNoContentError()
	}
	return antigravityCompatEmptyStreamError()
}

func antigravityCompatCommittedNoContentError() error {
	logger.LegacyPrintf("service.antigravity_gateway", "Antigravity compatibility stream committed headers/keepalive without content, releasing sticky binding")
	return errAntigravityCommittedNoContent
}

func antigravityCompatEmptyStreamError() error {
	logger.LegacyPrintf("service.antigravity_gateway", "Empty Antigravity compatibility stream, triggering failover")
	return &UpstreamFailoverError{
		StatusCode:             http.StatusBadGateway,
		ResponseBody:           []byte(`{"error":"empty stream response from upstream"}`),
		RetryableOnSameAccount: true,
	}
}

func (s *AntigravityGatewayService) handleChatCompletionsStreamingFromAntigravity(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	includeUsage bool,
) (*antigravityStreamResult, error) {
	return s.handleAntigravityCompatStream(
		c,
		resp,
		startTime,
		originalModel,
		newAntigravityChatStreamAdapter(originalModel, includeUsage),
		"antigravity chat completions stream",
	)
}

func (s *AntigravityGatewayService) handleResponsesStreamingFromAntigravity(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	clientToolMapping ...apicompat.ResponsesClientToolMapping,
) (*antigravityStreamResult, error) {
	mapping := apicompat.ResponsesClientToolMapping{}
	if len(clientToolMapping) > 0 {
		mapping = clientToolMapping[0]
	}
	return s.handleAntigravityCompatStream(
		c,
		resp,
		startTime,
		originalModel,
		newAntigravityResponsesStreamAdapterWithMapping(originalModel, mapping),
		"antigravity responses stream",
	)
}

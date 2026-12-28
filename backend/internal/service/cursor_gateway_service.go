package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/cursor"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/httpclient"
	"github.com/tidwall/gjson"
)

type cursorNativeDriver interface {
	Run(context.Context, cursor.Credentials, []cursor.ChatMessage, string, func(cursor.StreamEvent) error) (cursor.TokenUsage, error)
	AvailableModels(context.Context, cursor.Credentials) ([]cursor.AvailableModel, error)
}

type CursorGatewayService struct {
	sessions         *CursorSessionProvider
	native           cursorNativeDriver
	settings         SettingRepository
	relayClient      *http.Client
	locks            sync.Map
	toolMu           sync.Mutex
	toolIDs          map[string]cursor.ToolCall
	toolIDExpires    map[string]time.Time
	toolIDOrder      []string
	toolStore        cursor.ToolIdentityStore
	toolStoreWarning sync.Once
	catalogMu        sync.Mutex
	catalog          map[string]cursorCatalogEntry
}

// Native calls also include direct account probes, which bypass the scheduler.
// Keep one counter per account so changing the configured limit never creates
// a second semaphore while calls are still running. Like the former locks,
// these entries live for the lifetime of the gateway.
type cursorNativeSlots struct {
	mu      sync.Mutex
	active  int
	changed chan struct{}
}

func (gateway *CursorGatewayService) acquireNativeSlot(ctx context.Context, account *Account) (func(), error) {
	value, _ := gateway.locks.LoadOrStore(account.ID, &cursorNativeSlots{changed: make(chan struct{})})
	slots, ok := value.(*cursorNativeSlots)
	if !ok || slots == nil {
		return nil, errors.New("cursor: invalid native slot state")
	}
	for {
		slots.mu.Lock()
		if err := ctx.Err(); err != nil {
			slots.mu.Unlock()
			return nil, err
		}
		if slots.active < max(1, account.Concurrency) {
			slots.active++
			slots.mu.Unlock()
			return func() {
				slots.mu.Lock()
				slots.active--
				close(slots.changed)
				slots.changed = make(chan struct{})
				slots.mu.Unlock()
			}, nil
		}
		changed := slots.changed
		slots.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

type cursorCatalogEntry struct {
	models  []cursor.AvailableModel
	expires time.Time
}

func NewCursorGatewayService(sessions *CursorSessionProvider, settings SettingRepository) *CursorGatewayService {
	return &CursorGatewayService{sessions: sessions, settings: settings, native: cursor.NewClient(), relayClient: &http.Client{Transport: httpclient.NewPublicTransport(&http.Transport{Proxy: http.ProxyFromEnvironment}), Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, catalog: make(map[string]cursorCatalogEntry)}
}

var cursorNonTextMessage = cursor.ErrNonTextContent.Error()

// cursorNonTextFailover moves a request with media the Cursor Run cannot carry
// (anything but inline images) to another configured platform. Nothing has been
// sent upstream, so skipping Cursor for this request is safe. It returns nil
// when the request is not a media rejection or no other platform is configured,
// so a Cursor-only route still gets the explicit 400.
func cursorNonTextFailover(ctx context.Context, account *Account, err error) error {
	if account == nil || !errors.Is(err, cursor.ErrNonTextContent) || !hasAlternateCompositePlatform(ctx, account.Platform) {
		return nil
	}
	return &UpstreamFailoverError{StatusCode: http.StatusBadRequest,
		Reason: RequestCompatibilityRejectedReason, Scope: GatewayFailureScopeRequest,
		NextAccountAction: NextAccountRetry, ExcludePlatformOnFailover: true,
		ClientStatusCode: http.StatusBadRequest, ClientMessage: cursorNonTextMessage}
}

func cursorUpstreamStatus(err error) int {
	if err == nil {
		return 0
	}
	var upstream *cursor.HTTPError
	if errors.As(err, &upstream) {
		return upstream.Status
	}
	var connect *cursor.ConnectError
	if errors.As(err, &connect) {
		switch connect.Code {
		case "unauthenticated":
			return http.StatusUnauthorized
		case "permission_denied":
			return http.StatusForbidden
		case "resource_exhausted":
			return http.StatusTooManyRequests
		}
	}
	return http.StatusBadGateway
}

func cursorAuthFailure(err error) bool {
	status := cursorUpstreamStatus(err)
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

func cursorNativeFailover(err error) error {
	if !cursorAuthFailure(err) {
		return cursorFailover(err)
	}
	return &UpstreamFailoverError{StatusCode: cursorUpstreamStatus(err), Cause: err,
		Stage: GatewayFailureStageAccountAuth, Scope: GatewayFailureScopeAccount,
		Reason: CursorAccountAuthFailedReason, NextAccountAction: NextAccountRetry,
		ClientStatusCode: http.StatusBadGateway, ClientMessage: "Cursor upstream account authentication failed"}
}

func cursorFailover(err error) error {
	if IsAttemptAdmissionError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	status, diagnostic := cursorUpstreamStatus(err), cursor.DiagnosticCode(err)
	if status == http.StatusTooManyRequests && diagnostic == "connect_resource_exhausted" {
		return &UpstreamFailoverError{StatusCode: http.StatusTooManyRequests, ClientStatusCode: http.StatusTooManyRequests,
			Cause:  err,
			Reason: "resource_exhausted", ClientMessage: "Cursor upstream resource_exhausted",
			ResponseBody: []byte(`{"error":{"type":"rate_limit_error","code":"resource_exhausted","message":"Cursor upstream resource_exhausted"}}`)}
	}
	failure := &UpstreamFailoverError{StatusCode: status, Cause: err, Reason: GatewayFailureReason(diagnostic), ResponseBody: []byte("Cursor upstream request failed: " + diagnostic)}
	if status == http.StatusTooManyRequests {
		failure.ClientStatusCode = status
	}
	return failure
}

func (gateway *CursorGatewayService) credentials(ctx context.Context, account *Account, token string) cursor.Credentials {
	version := account.GetCredential("client_version")
	if version == "" && gateway.settings != nil {
		version, _ = gateway.settings.GetValue(ctx, "cursor_client_version")
	}
	return cursor.Credentials{AccessToken: token, MachineID: account.GetCredential("machine_id"), MacMachineID: account.GetCredential("mac_machine_id"), ClientVersion: version}
}

func (gateway *CursorGatewayService) picker(ctx context.Context, account *Account, credentials cursor.Credentials) ([]cursor.AvailableModel, error) {
	key := cursorSessionKey(account)
	gateway.catalogMu.Lock()
	cached := gateway.catalog[key]
	gateway.catalogMu.Unlock()
	if time.Now().Before(cached.expires) {
		return cached.models, nil
	}
	models, err := gateway.native.AvailableModels(ctx, credentials)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(models, func(model cursor.AvailableModel) bool {
		return strings.TrimSpace(model.ID) != ""
	}) {
		return nil, errors.New("cursor: empty picker")
	}
	gateway.catalogMu.Lock()
	if gateway.catalog == nil {
		gateway.catalog = make(map[string]cursorCatalogEntry)
	}
	gateway.catalog[key] = cursorCatalogEntry{models: models, expires: time.Now().Add(5 * time.Minute)}
	gateway.catalogMu.Unlock()
	return models, nil
}

func (gateway *CursorGatewayService) ForwardAsChatCompletions(ctx context.Context, requestContext *gin.Context, account *Account, body []byte) (*ForwardResult, error) {
	return gateway.forwardChat(ctx, requestContext, account, body, &cursorOutput{context: requestContext})
}

func (gateway *CursorGatewayService) forwardChat(ctx context.Context, requestContext *gin.Context, account *Account, body []byte, output *cursorOutput) (*ForwardResult, error) {
	ctx, egressErr := cursorAccountContext(ctx, account)
	if egressErr != nil {
		return nil, egressErr
	}
	if gateway == nil {
		return nil, cursorFailover(errors.New("unavailable"))
	}

	requestedModel := gjson.GetBytes(body, "model").String()
	if strings.EqualFold(account.GetMappedModel(requestedModel), "echo-model") && !cursorHasConfiguredEchoPrice(requestContext, requestedModel) {
		err := fmt.Errorf("model_pricing_unavailable: no verified Cursor price for echo-model")
		requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "model_pricing_unavailable", "message": err.Error()}))
		return nil, err
	}
	if account.Type == AccountTypeUpstream {
		return gateway.forwardRelayChatOutput(ctx, requestContext, account, body, output)
	}
	if account.Type != AccountTypeAPIKey && account.Type != AccountTypeOAuth {
		return nil, cursorFailover(errors.New("unsupported account"))
	}
	maxEffort := ""
	if group := nativeReasoningGroup(requestContext, PlatformCursor); group != nil {
		var err error
		body, _, err = ApplyReasoningEffortPolicy(body, group.MaxReasoningEffort, group.ReasoningEffortMappings, group.MaxReasoningEffortOverLimit)
		if err != nil {
			status, kind := nativePolicyErrorResponse(err)
			requestContext.JSON(status, cursorErrorPayload(output.protocol, gin.H{"type": kind, "message": err.Error()}))
			return nil, err
		}
		maxEffort = NormalizeMaxReasoningEffort(group.MaxReasoningEffort)
	}
	var request struct {
		Model           string               `json:"model"`
		Messages        []cursor.ChatMessage `json:"messages"`
		Stream          bool                 `json:"stream"`
		ReasoningEffort string               `json:"reasoning_effort"`
		Fast            *bool                `json:"fast"`
		Thinking        *bool                `json:"cursor_thinking"`
		ThinkingConfig  json.RawMessage      `json:"thinking"`
		Reasoning       struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Tools         []apicompat.ChatTool `json:"tools"`
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	err := json.Unmarshal(body, &request)
	if err == nil {
		err = cursor.CheckImageBudget(request.Messages)
	}
	if err != nil || request.Model == "" || len(request.Messages) == 0 {
		message := "Cursor requires valid text messages and function tools"
		if errors.Is(err, cursor.ErrNonTextContent) {
			// The request carries media the Run cannot take; keep the error
			// explicit instead of reporting malformed JSON, and never forward
			// the part as text.
			message = cursorNonTextMessage
			if failover := cursorNonTextFailover(ctx, account, err); failover != nil {
				return nil, failover
			}
		} else if errors.Is(err, cursor.ErrInvalidImage) {
			message = err.Error()
		}
		requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": message}))
		return nil, fmt.Errorf("cursor: invalid Chat request")
	}
	var definitions []cursor.ToolDefinition
	names := make(map[string]bool)
	for _, tool := range request.Tools {
		if tool.Type != "function" || tool.Function == nil || tool.Function.Name == "" || names[tool.Function.Name] {
			requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": "Cursor requires unique function tools"}))
			return nil, fmt.Errorf("cursor: invalid tools")
		}
		schema := tool.Function.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		var object map[string]any
		if json.Unmarshal(schema, &object) != nil || object == nil {
			requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": "Cursor requires an object tool schema"}))
			return nil, fmt.Errorf("cursor: invalid tool schema")
		}
		names[tool.Function.Name] = true
		definitions = append(definitions, cursor.ToolDefinition{Name: tool.Function.Name, Description: tool.Function.Description, Server: "api", InputSchema: schema})
	}
	if request.Thinking == nil && len(request.ThinkingConfig) > 0 && string(request.ThinkingConfig) != "null" {
		var enabled bool
		if json.Unmarshal(request.ThinkingConfig, &enabled) != nil {
			var thinking struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(request.ThinkingConfig, &thinking) != nil || (thinking.Type != "enabled" && thinking.Type != "adaptive" && thinking.Type != "disabled") {
				requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": "cursor: invalid thinking option"}))
				return nil, fmt.Errorf("cursor: invalid thinking option")
			}
			enabled = thinking.Type != "disabled"
		}
		request.Thinking = &enabled
	}
	// Also guard direct callers (account probes) that do not pass the scheduler.
	release, err := gateway.acquireNativeSlot(ctx, account)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := gateway.restoreToolIDs(ctx, request.Messages); err != nil {
		requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": err.Error()}))
		return nil, err
	}
	started := time.Now()
	token, err := gateway.sessions.GetSessionToken(ctx, account, "")
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		appendCursorNativeFailure(ctx, requestContext, account, "session", err)
		return nil, cursorNativeFailover(err)
	}
	credentials := gateway.credentials(ctx, account, token)
	refreshUsed := false
	refreshSession := func(stage string, rejection error, run ...*cursor.RunDiagnostics) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		refreshUsed = true
		appendCursorNativeFailure(ctx, requestContext, account, stage, rejection, run...)
		token, refreshErr := gateway.sessions.GetSessionToken(ctx, account, credentials.AccessToken)
		if err := ctx.Err(); err != nil {
			return err
		}
		if refreshErr != nil {
			appendCursorNativeFailure(ctx, requestContext, account, "session_refresh", refreshErr)
			return cursorNativeFailover(rejection)
		}
		if token == credentials.AccessToken {
			return cursorNativeFailover(rejection)
		}
		credentials.AccessToken = token
		return nil
	}
	effort := request.ReasoningEffort
	if effort == "" {
		effort = request.Reasoning.Effort
	}
	selectedModel := account.GetMappedModel(request.Model)
	models, pickerErr := gateway.picker(ctx, account, credentials)
	if cursorUpstreamStatus(pickerErr) == http.StatusUnauthorized {
		if err := refreshSession("picker", pickerErr); err != nil {
			return nil, err
		}
		models, pickerErr = gateway.picker(ctx, account, credentials)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if pickerErr != nil {
		status := cursorUpstreamStatus(pickerErr)
		if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests || errors.Is(pickerErr, context.Canceled) {
			appendCursorNativeFailure(ctx, requestContext, account, "picker", pickerErr)
			return nil, cursorNativeFailover(pickerErr)
		}
		// Keep the existing offline presets and the automatic protocol selector.
		models = append(CursorPresetModels(), cursor.AvailableModel{ID: cursor.AutoModelID, RunSlug: cursor.AutoModelID})
	}
	model, err := cursor.ResolveModelVariant(selectedModel, cursor.RunOptions{Effort: effort, MaxEffort: maxEffort, Fast: request.Fast, Thinking: request.Thinking}, models)
	if errors.Is(err, cursor.ErrVariantUnavailable) {
		if pickerErr != nil {
			appendCursorNativeFailure(ctx, requestContext, account, "picker", pickerErr)
			return nil, &UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable, Cause: pickerErr,
				Reason: CursorPickerUnavailableReason, Scope: GatewayFailureScopeRequest,
				NextAccountAction: NextAccountRetry, RequestScopedTransient: true,
				ClientStatusCode: http.StatusServiceUnavailable, ClientMessage: "Cursor model catalog temporarily unavailable"}
		}
		// No inference request has been submitted: let the existing scheduler
		// try the next authorized target without writing a client response.
		return nil, &UpstreamFailoverError{StatusCode: http.StatusBadRequest,
			Reason: RequestCompatibilityRejectedReason, Scope: GatewayFailureScopeRequest,
			NextAccountAction: NextAccountRetry, ClientStatusCode: http.StatusBadRequest, ClientMessage: err.Error()}
	}
	if err != nil {
		requestContext.JSON(http.StatusBadRequest, cursorErrorPayload(output.protocol, gin.H{"type": "invalid_request_error", "message": err.Error()}))
		return nil, err
	}
	completionID := "chatcmpl-" + uuid.NewString()
	switch output.protocol {
	case APIProtocolAnthropic:
		completionID = "msg-" + uuid.NewString()
	case APIProtocolResponses:
		completionID = "resp_" + uuid.NewString()
	}
	var text, thinking strings.Builder
	var toolCalls []gin.H
	seenCalls := make(map[string]bool)
	var firstToken *int
	emitted := false
	// Standard API clients execute tools after this response closes. The native
	// driver acknowledges deferred_to_client immediately and drains to turn_ended.
	// Keep every tool call, but hide text generated in response to that deferral.
	writeEvent := func(event cursor.StreamEvent) error {
		if event.ToolCall == nil && (event.Text == "" || len(toolCalls) > 0) {
			return nil
		}
		if firstToken == nil {
			elapsed := int(time.Since(started).Milliseconds())
			firstToken = &elapsed
		}
		if event.ToolCall != nil {
			call := event.ToolCall
			if seenCalls[call.CallID] {
				return nil
			}
			name := call.ToolName
			if name == "" {
				name = strings.TrimPrefix(call.Name, "api-")
			}
			if !names[name] {
				return fmt.Errorf("cursor: upstream requested undeclared tool")
			}
			seenCalls[call.CallID] = true
			toolCalls = append(toolCalls, gin.H{"id": gateway.publicToolID(ctx, *call), "type": "function", "function": gin.H{"name": name, "arguments": string(call.Arguments)}})
		} else if event.Type == "thinking" {
			// strings.Builder writes always return a nil error.
			_, _ = thinking.WriteString(event.Text)
		} else {
			// strings.Builder writes always return a nil error.
			_, _ = text.WriteString(event.Text)
		}
		if !request.Stream {
			return nil
		}
		if !emitted {
			requestContext.Header("Content-Type", "text/event-stream")
			requestContext.Header("Cache-Control", "no-cache")
			emitted = true
		}
		delta := gin.H{"content": event.Text}
		if event.Type == "thinking" {
			delta = gin.H{"reasoning_content": event.Text}
		}
		if event.ToolCall != nil {
			call := toolCalls[len(toolCalls)-1]
			delta = gin.H{"tool_calls": []any{gin.H{"index": len(toolCalls) - 1, "id": call["id"], "type": "function", "function": call["function"]}}}
		}
		return output.chunk(gin.H{"id": completionID, "object": "chat.completion.chunk", "created": started.Unix(), "model": request.Model, "choices": []any{gin.H{"index": 0, "delta": delta, "finish_reason": nil}}})
	}
	var sendBindingError error
	ctx = cursor.WithGenerationSendHook(ctx, func(request *http.Request, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
		if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
			// The picker transforms the selected model into a private Run variant.
			// Reauthorize its saved selection, not the parameterized protocol slug.
			if err := validateAccountForwardModel(request.Context(), plan.catalogRepo, account, selectedModel, "chat_completions"); err != nil {
				sendBindingError = err
				return nil, err
			}
			request = request.WithContext(withNativeLaneModel(request.Context(), account, selectedModel))
		}
		return generationHTTP(request, account.ID, send)
	})
	var runDiagnostic *cursor.RunDiagnostics
	ctx = cursor.WithRunDiagnosticsHook(ctx, func(diagnostic cursor.RunDiagnostics) { runDiagnostic = &diagnostic })
	run := func() (cursor.TokenUsage, error) {
		if err := ctx.Err(); err != nil {
			return cursor.TokenUsage{}, err
		}
		runDiagnostic = nil
		if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
			if err := validateAccountForwardModel(ctx, plan.catalogRepo, account, selectedModel, "chat_completions"); err != nil {
				return cursor.TokenUsage{}, err
			}
		}
		if len(definitions) == 0 {
			return gateway.native.Run(ctx, credentials, request.Messages, model, writeEvent)
		}
		driver, ok := gateway.native.(interface {
			RunWithTools(context.Context, cursor.Credentials, []cursor.ChatMessage, string, cursor.ToolOptions, func(cursor.StreamEvent) error) (cursor.TokenUsage, error)
		})
		if !ok {
			return cursor.TokenUsage{}, fmt.Errorf("cursor: native tool driver unavailable")
		}
		return driver.RunWithTools(ctx, credentials, request.Messages, model, cursor.ToolOptions{Definitions: definitions}, writeEvent)
	}
	usage, err := run()
	noOutput := func() bool {
		return !emitted && text.Len() == 0 && thinking.Len() == 0 && len(toolCalls) == 0
	}
	if !refreshUsed && noOutput() && cursorUpstreamStatus(err) == http.StatusUnauthorized {
		if err := refreshSession("native_run", err, runDiagnostic); err != nil {
			return nil, err
		}
		usage, err = run()
	}
	// Keep send-time binding rejection authoritative, including injected drivers
	// that do not retain a typed cause when returning a hook error.
	if sendBindingError != nil {
		err = sendBindingError
	}
	if err != nil && noOutput() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if errors.Is(err, ErrAccountModelUnsupported) {
			return nil, modelBindingRejectedFailover(requestContext, account, err, OpsUpstreamErrorEvent{}, gatewayModelBindingRejectedBody)
		}
		if laneErr, ok := laneAdmissionFailoverError(ctx, requestContext, account, err, OpsUpstreamErrorEvent{}); ok {
			return nil, laneErr
		}
		appendCursorNativeFailure(ctx, requestContext, account, "native_run", err, runDiagnostic)
		var connect *cursor.ConnectError
		if errors.As(err, &connect) && connect.Code == "resource_exhausted" {
			GatewayRequestPlanFromContext(ctx).MarkLastAttemptPreGenerationRejected()
		}
		return nil, cursorNativeFailover(err)
	}
	if err != nil && !errors.Is(err, ErrAccountModelUnsupported) {
		appendCursorNativeFailure(ctx, requestContext, account, "native_run", err, runDiagnostic)
	}
	if text.Len() == 0 && thinking.Len() == 0 && len(toolCalls) == 0 && usage.Estimated && err == nil {
		return nil, cursorFailover(fmt.Errorf("cursor: empty response"))
	}
	if usage.OutputTokens == 0 && usage.ReasoningTokens > 0 {
		usage.OutputTokens = usage.ReasoningTokens
	}
	if usage.Estimated {
		inputCharacters := 0
		for _, message := range request.Messages {
			inputCharacters += utf8.RuneCountInString(message.Content)
		}
		usage.InputTokens = max(1, (inputCharacters+3)/4)
		if usage.OutputTokens == 0 {
			usage.OutputTokens = max(1, (utf8.RuneCountInString(text.String())+utf8.RuneCountInString(thinking.String())+3)/4)
		}
		slog.InfoContext(ctx, "Cursor usage estimated", "account_id", account.ID, "usage_source", "estimated_missing_turn_ended")
	}
	result := &ForwardResult{RequestID: completionID, Model: request.Model, UpstreamModel: model, ReasoningEffort: optionalTrimmedStringPtr(cursor.ResolvedModelEffort(model)), Stream: request.Stream, Duration: time.Since(started), FirstTokenMs: firstToken, Usage: ClaudeUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, CacheReadInputTokens: usage.CacheReadTokens, CacheCreationInputTokens: usage.CacheWriteTokens}}
	chatUsage := cursorChatUsage(usage)
	finishReason := "stop"
	if len(toolCalls) > 0 {
		finishReason = "tool_calls"
	}
	if request.Stream {
		if !emitted {
			requestContext.Header("Content-Type", "text/event-stream")
		}
		if err != nil {
			_ = output.chunk(gin.H{"error": gin.H{"type": "upstream_error", "message": "Cursor stream interrupted"}})
			return result, err
		}
		if writeErr := output.chunk(gin.H{"id": completionID, "object": "chat.completion.chunk", "created": started.Unix(), "model": request.Model, "choices": []any{gin.H{"index": 0, "delta": gin.H{}, "finish_reason": finishReason}}}); writeErr != nil {
			result.ClientDisconnect = true
			return result, writeErr
		}
		if request.StreamOptions.IncludeUsage || output.protocol != "" {
			if writeErr := output.chunk(gin.H{"id": completionID, "object": "chat.completion.chunk", "model": request.Model, "choices": []any{}, "usage": chatUsage}); writeErr != nil {
				result.ClientDisconnect = true
				return result, writeErr
			}
		}
		err = output.finish(usage.Estimated)
	} else {
		message := gin.H{"role": "assistant", "content": text.String()}
		if len(toolCalls) > 0 {
			message["tool_calls"] = toolCalls
		}
		if thinking.Len() > 0 {
			message["reasoning_content"] = thinking.String()
		}
		if usage.Estimated {
			writeCursorEstimatedUsageHeaders(requestContext)
		}
		err = output.response(gin.H{"id": completionID, "object": "chat.completion", "created": started.Unix(), "model": request.Model, "choices": []any{gin.H{"index": 0, "message": message, "finish_reason": finishReason}}, "usage": chatUsage})
	}
	return result, err
}

// Echo has no published Cursor tariff. An explicitly configured operator sale
// is sufficient; check the requested billing name, including account aliases.
func cursorHasConfiguredEchoPrice(c *gin.Context, model string) bool {
	card := matchGroupModelPricing(nativeReasoningGroup(c, PlatformCursor), model, PlatformCursor)
	return card != nil && (card.BillingMode == "" || card.BillingMode == BillingModeToken) &&
		card.InputPrice != nil && positiveFinite(*card.InputPrice) &&
		card.OutputPrice != nil && positiveFinite(*card.OutputPrice)
}

func cursorWriteSSE(requestContext *gin.Context, payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(requestContext.Writer, "data: %s\n\n", encoded)
	requestContext.Writer.Flush()
	return err
}

func cursorChatUsage(usage cursor.TokenUsage) gin.H {
	prompt := usage.InputTokens + usage.CacheReadTokens + usage.CacheWriteTokens
	return gin.H{"prompt_tokens": prompt, "completion_tokens": usage.OutputTokens, "total_tokens": prompt + usage.OutputTokens, "prompt_tokens_details": gin.H{"cached_tokens": usage.CacheReadTokens, "cache_write_tokens": usage.CacheWriteTokens}, "completion_tokens_details": gin.H{"reasoning_tokens": usage.ReasoningTokens}, "estimated": usage.Estimated}
}

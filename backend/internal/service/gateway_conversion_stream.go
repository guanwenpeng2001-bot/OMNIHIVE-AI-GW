package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/util/responseheaders"
)

// conversionStreamSink holds converted SSE until the first semantic model
// output so a pre-output upstream break can still fail over.
type conversionStreamSink struct {
	svc       *GatewayService
	c         *gin.Context
	resp      *http.Response
	committed bool
	pending   []string
}

func newConversionStreamSink(svc *GatewayService, c *gin.Context, resp *http.Response) *conversionStreamSink {
	return &conversionStreamSink{svc: svc, c: c, resp: resp}
}

func (w *conversionStreamSink) commit() {
	if w == nil || w.committed || w.c == nil || w.c.Writer == nil {
		return
	}
	w.committed = true
	if w.svc != nil && w.svc.responseHeaderFilter != nil && w.resp != nil {
		responseheaders.WriteFilteredHeaders(w.c.Writer.Header(), w.resp.Header, w.svc.responseHeaderFilter)
	}
	w.c.Writer.Header().Set("Content-Type", "text/event-stream")
	w.c.Writer.Header().Set("Cache-Control", "no-cache")
	w.c.Writer.Header().Set("Connection", "keep-alive")
	w.c.Writer.Header().Set("X-Accel-Buffering", "no")
	w.c.Writer.WriteHeader(http.StatusOK)
	for _, payload := range w.pending {
		_, _ = fmt.Fprint(w.c.Writer, payload)
	}
	w.pending = nil
	w.c.Writer.Flush()
}

func (w *conversionStreamSink) write(payload string) error {
	if w == nil || w.c == nil || w.c.Writer == nil {
		return nil
	}
	if !w.committed {
		w.pending = append(w.pending, payload)
		return nil
	}
	_, err := fmt.Fprint(w.c.Writer, payload)
	return err
}

func (w *conversionStreamSink) flush() {
	if w != nil && w.committed && w.c != nil && w.c.Writer != nil {
		w.c.Writer.Flush()
	}
}

func gatewayConversionPreOutputFailover(c *gin.Context, usage ClaudeUsage, firstTokenMs *int, err error) error {
	var requestContext context.Context
	if c != nil && c.Request != nil {
		requestContext = c.Request.Context()
	}
	if firstTokenMs != nil || usage.hasObservedTokens() || !isOpenAIUpstreamStreamReadFailure(err, requestContext) {
		return newOpenAIUpstreamStreamReadError(err)
	}
	code, message := classifyOpenAIUpstreamStreamReadError(err)
	payload, _ := json.Marshal(gin.H{
		"error": gin.H{
			"type":    "upstream_error",
			"code":    code,
			"message": message,
		},
	})
	return &UpstreamFailoverError{
		StatusCode:    http.StatusBadGateway,
		ResponseBody:  payload,
		ClientMessage: message,
	}
}

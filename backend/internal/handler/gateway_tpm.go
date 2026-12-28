package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/gatewayerror"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

func writeGatewayTPMWSError(ctx context.Context, conn *coderws.Conn, err error) {
	code := "TPM_STATE_UNAVAILABLE"
	var exceeded *service.TPMLimitExceeded
	if errors.As(err, &exceeded) {
		code = exceeded.Error()
	} else if errors.Is(err, service.ErrTPMEstimateUnavailable) {
		code = "TPM_ESTIMATE_UNAVAILABLE"
	} else if errors.Is(err, service.ErrTPMReservationConflict) {
		code = "TPM_RESERVATION_CONFLICT"
	}
	payload, _ := json.Marshal(gin.H{"type": "error", "error": gin.H{"type": "invalid_request_error", "code": code, "message": "token admission rejected for this turn"}})
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = conn.Write(writeCtx, coderws.MessageText, payload)
}

func writeGatewayAdmissionRequestError(c *gin.Context, err error) bool {
	if errors.Is(err, journal.ErrScope) {
		writeGatewayAdmissionTerminal(c, http.StatusForbidden, "permission_error", "", "Access denied", time.Time{}, false)
		return true
	}
	if errors.Is(err, service.ErrAttemptOutcomeUnknown) {
		writeGatewayAdmissionTerminal(c, http.StatusBadGateway, "upstream_error", "", "Upstream submission outcome unknown", time.Time{}, false)
		return true
	}
	if errors.Is(err, journal.ErrDispatch) || errors.Is(err, service.ErrAttemptBudgetExhausted) {
		writeGatewayAdmissionTerminal(c, http.StatusServiceUnavailable, "api_error", "", "Request dispatch unavailable", time.Time{}, false)
		return true
	}
	var exceeded *service.TPMLimitExceeded
	if errors.As(err, &exceeded) && exceeded.Scope == service.TPMScopeAccount {
		return false
	}
	return writeGatewayTPMError(c, err)
}

const tpmLimitMessage = "token budget for the admission minute is exhausted"

func writeExhaustedGatewayTPM(c *gin.Context, failure *service.UpstreamFailoverError, streamStarted bool) bool {
	if failure == nil || failure.TPM == nil {
		return false
	}
	writeGatewayTPMLimit(c, failure.TPM, streamStarted)
	return true
}

func writeGatewayTPMLimit(c *gin.Context, limit *service.TPMLimitExceeded, streamStarted bool) {
	writeGatewayAdmissionTerminal(c, http.StatusTooManyRequests, "rate_limit_error", limit.Error(), tpmLimitMessage, limit.ResetAt, streamStarted)
}

// writeGatewayTPMError exposes scope and reset only, never an account identity,
// another user's activity, or the shared group's remaining capacity.
func writeGatewayTPMError(c *gin.Context, err error) bool {
	var exceeded *service.TPMLimitExceeded
	switch {
	case errors.As(err, &exceeded):
		writeGatewayTPMLimit(c, exceeded, false)
	case errors.Is(err, service.ErrTPMEstimateUnavailable):
		writeGatewayAdmissionTerminal(c, http.StatusBadRequest, "invalid_request_error", "TPM_ESTIMATE_UNAVAILABLE", "a verified input and output token bound is required while a token limit is enabled", time.Time{}, false)
	case errors.Is(err, service.ErrTPMStateUnavailable):
		writeGatewayAdmissionTerminal(c, http.StatusServiceUnavailable, "api_error", "TPM_STATE_UNAVAILABLE", "token admission state is unavailable", time.Time{}, false)
	case errors.Is(err, service.ErrTPMReservationConflict):
		writeGatewayAdmissionTerminal(c, http.StatusConflict, "invalid_request_error", "TPM_RESERVATION_CONFLICT", "token reservation does not match this upstream attempt", time.Time{}, false)
	default:
		return false
	}
	return true
}

func writeGatewayAdmissionTerminal(c *gin.Context, status int, errType, code, message string, resetAt time.Time, streamStarted bool) {
	if c == nil || c.Writer == nil {
		return
	}
	compactCommitted := service.StopOpenAICompactSSEKeepaliveCommitted(c)
	imagePaddingOnly := service.StopOpenAIImagesJSONKeepaliveCommitted(c) &&
		service.OpenAIImagesJSONKeepaliveAdjustedWrittenSize(c) < 0
	if failoverClientGone(c) || alreadyTerminal(c) || service.IsResponseCommitted(c) {
		return
	}

	if compactCommitted || streamTransportCommitted(c) || streamStarted && !c.Writer.Written() {
		if !c.Writer.Written() {
			c.Header("Content-Type", "text/event-stream")
		}
		service.MarkResponseCommitted(c)
		service.MarkOpsStreamError(c, errType, message, status)
		writeGatewayStreamTerminal(c, status, errType, code, message)
		return
	}
	if c.Writer.Written() && !imagePaddingOnly {
		return
	}
	emitGatewayTerminal(c, func() {
		service.MarkResponseCommitted(c)
		if !c.Writer.Written() && !resetAt.IsZero() {
			if seconds := service.RetryAfterSecondsUntil(resetAt, time.Now()); seconds > 0 {
				c.Header("Retry-After", strconv.Itoa(seconds))
			}
		}
		if code == "" {
			code = errType
		}
		gatewayerror.Write(c, status, code, message)
	})
}

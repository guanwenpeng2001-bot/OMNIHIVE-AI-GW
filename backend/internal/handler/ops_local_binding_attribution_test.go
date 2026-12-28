package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpsLocalBindingAttribution(t *testing.T) {
	for _, earlierHTTP := range []bool{false, true} {
		requestContext, _ := gin.CreateTestContext(httptest.NewRecorder())
		events := []*service.OpsUpstreamErrorEvent{}
		if earlierHTTP {
			events = append(events, &service.OpsUpstreamErrorEvent{Kind: "http_error", UpstreamStatusCode: 503})
		}
		events = append(events, &service.OpsUpstreamErrorEvent{Kind: string(service.ModelBindingRejectedReason), Message: service.ModelBindingRejectedClientMessage})
		requestContext.Set(service.OpsUpstreamErrorsKey, events)
		phase, _, owner, source := classifyOpsErrorLog(requestContext, "invalid_request_error", service.ModelBindingRejectedClientMessage, "", 422)
		require.Equal(t, "routing", phase)
		require.Equal(t, "platform", owner)
		require.Equal(t, "gateway", source)
		entry := &service.OpsInsertErrorLogInput{}
		applyOpsUpstreamFieldsFromContext(requestContext, entry)
		require.Nil(t, entry.UpstreamStatusCode)
		require.Len(t, entry.UpstreamErrors, len(events))
		applyOpsStreamErrorSnapshot(entry, service.OpsStreamError{UpstreamStatus: 503, UpstreamErrors: events})
		require.Equal(t, "routing", entry.ErrorPhase)
		require.Equal(t, "platform", entry.ErrorOwner)
		require.Equal(t, "gateway", entry.ErrorSource)
		require.Nil(t, entry.UpstreamStatusCode)
		events = append(events, &service.OpsUpstreamErrorEvent{Kind: "http_error", UpstreamStatusCode: 503})
		requestContext.Set(service.OpsUpstreamErrorsKey, events)
		phase, _, owner, source = classifyOpsErrorLog(requestContext, "api_error", "provider unavailable", "", 503)
		require.Equal(t, "upstream", phase)
		require.Equal(t, "provider", owner)
		require.Equal(t, "upstream_http", source)
	}
}

func TestOpsLaneAdmissionAttribution(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		reason               service.GatewayFailureReason
		status               int
		phase, owner, source string
		limited              bool
	}{
		{"pricing", service.LanePricingUnavailableReason, 422, "routing", "platform", "gateway", false},
		{"budget_limit", service.LaneBudgetExceededReason, 429, "request", "client", "client_request", true},
		{"budget_unavailable", service.LaneBudgetExceededReason, 503, "routing", "platform", "gateway", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			provider := &service.OpsUpstreamErrorEvent{Kind: "http_error", UpstreamStatusCode: http.StatusServiceUnavailable}
			local := &service.OpsUpstreamErrorEvent{Kind: string(tc.reason)}
			events := []*service.OpsUpstreamErrorEvent{provider, local, nil}
			c.Set(service.OpsUpstreamErrorsKey, events)
			phase, limited, owner, source := classifyOpsErrorLog(c, "api_error", "redacted", "", tc.status)
			require.Equal(t, tc.phase, phase)
			require.Equal(t, tc.owner, owner)
			require.Equal(t, tc.source, source)
			require.Equal(t, tc.limited, limited)
			entry := &service.OpsInsertErrorLogInput{StatusCode: tc.status, IsBusinessLimited: !tc.limited}
			applyOpsStreamErrorSnapshot(entry, service.OpsStreamError{IntendedStatus: tc.status, UpstreamStatus: 503, UpstreamErrors: events})
			require.Equal(t, tc.phase, entry.ErrorPhase)
			require.Equal(t, tc.owner, entry.ErrorOwner)
			require.Equal(t, tc.source, entry.ErrorSource)
			require.Equal(t, tc.limited, entry.IsBusinessLimited)
			require.Nil(t, entry.UpstreamStatusCode)
			require.Equal(t, events, entry.UpstreamErrors)
			c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{local, provider, nil})
			phase, limited, owner, source = classifyOpsErrorLog(c, "api_error", "No applicable pricing is available for this model", "", 503)
			require.Equal(t, "upstream", phase)
			require.Equal(t, "provider", owner)
			require.Equal(t, "upstream_http", source)
			require.False(t, limited)
		})
	}
}

func TestOpsLocalPriceLog(t *testing.T) {
	for _, outcome := range []string{"rejected", "recovered", "stream"} {
		t.Run(outcome, func(t *testing.T) {
			setupOpsErrorLogTestQueue(t, 2)
			ops := service.NewOpsService(&ingressRejectOpsRepo{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			router := gin.New()
			router.Use(OpsErrorLoggerMiddleware(ops))
			router.POST("/v1/responses", func(c *gin.Context) {
				c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
					Kind: string(service.LanePricingUnavailableReason), Message: "No applicable pricing is available for this model",
				}})
				switch outcome {
				case "recovered":
					c.JSON(http.StatusOK, gin.H{"status": "completed"})
				case "stream":
					c.Header("Content-Type", "text/event-stream")
					c.String(http.StatusOK, ": ping\n\n")
					writeGatewayStreamTerminal(c, 422, "invalid_request_error", string(service.LanePricingUnavailableReason), "No applicable pricing is available for this model")
				default:
					c.JSON(422, gin.H{"error": gin.H{"type": "invalid_request_error", "code": service.LanePricingUnavailableReason, "message": "No applicable pricing is available for this model"}})
				}
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
			require.Equal(t, int64(1), OpsErrorLogQueueLength())
			entry := (<-opsErrorLogQueue).entry
			require.Equal(t, "routing", entry.ErrorPhase)
			require.Equal(t, "platform", entry.ErrorOwner)
			require.Equal(t, "gateway", entry.ErrorSource)
			require.Nil(t, entry.UpstreamStatusCode)
			require.False(t, entry.IsBusinessLimited)
			require.NotNil(t, entry.UpstreamErrorsJSON)
			if outcome == "recovered" {
				require.Equal(t, 200, entry.StatusCode)
				require.NotContains(t, entry.ErrorMessage, "Recovered upstream")
			} else {
				require.Equal(t, 422, entry.StatusCode)
			}
		})
	}
}

func TestOpsPreferredFailoverAttribution(t *testing.T) {
	for _, tc := range []struct {
		name           string
		upstreamStatus int
		trailing       service.GatewayFailureReason
		stream         bool
	}{
		{"price", 503, service.LanePricingUnavailableReason, false},
		{"stream price", 503, service.LanePricingUnavailableReason, true},
		{"same status", 429, service.LaneBudgetExceededReason, false},
		{"stream same status", 429, service.LaneBudgetExceededReason, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupOpsErrorLogTestQueue(t, 2)
			ops := service.NewOpsService(&ingressRejectOpsRepo{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			router := gin.New()
			router.Use(OpsErrorLoggerMiddleware(ops))
			router.POST("/v1/responses", func(c *gin.Context) {
				c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{
					{AccountID: 8, Kind: "http_error", UpstreamStatusCode: tc.upstreamStatus, Message: "provider refused"},
					{AccountID: 9, Kind: string(tc.trailing), Message: "local rejection"},
				})
				if tc.stream {
					c.Header("Content-Type", "text/event-stream")
					c.String(http.StatusOK, ": ping\n\n")
				}
				upstream := &service.UpstreamFailoverError{StatusCode: tc.upstreamStatus}
				local := &service.UpstreamFailoverError{Reason: tc.trailing}
				selected := preferredFailoverError(upstream, local)
				(&GatewayHandler{}).handleFailoverExhausted(c, selected, service.PlatformAntigravity, tc.stream)
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
			require.Equal(t, int64(1), OpsErrorLogQueueLength())
			entry := (<-opsErrorLogQueue).entry
			require.Equal(t, "upstream", entry.ErrorPhase)
			require.Equal(t, "provider", entry.ErrorOwner)
			require.Equal(t, "upstream_http", entry.ErrorSource)
			require.False(t, entry.IsBusinessLimited)
			require.NotNil(t, entry.UpstreamStatusCode)
			require.Equal(t, tc.upstreamStatus, *entry.UpstreamStatusCode)
			require.NotNil(t, entry.AccountID)
			require.Equal(t, int64(8), *entry.AccountID)
			require.NotNil(t, entry.UpstreamErrorsJSON)
			events, err := service.ParseOpsUpstreamErrors(*entry.UpstreamErrorsJSON)
			require.NoError(t, err)
			require.Len(t, events, 2)
			require.Equal(t, "http_error", events[0].Kind)
			require.Equal(t, string(tc.trailing), events[1].Kind)
		})
	}
}

func TestOpsSelectedMonitoringRule(t *testing.T) {
	for _, hidden := range []bool{true, false} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{
			{Kind: "http_error", UpstreamStatusCode: 503, SkipMonitoring: hidden},
			{Kind: string(service.LanePricingUnavailableReason), SkipMonitoring: !hidden},
		})
		service.SelectOpsFailover(c, &service.UpstreamFailoverError{StatusCode: 503})
		require.Equal(t, hidden, service.ShouldSkipOpsFailure(c))
		service.MarkOpsStreamError(c, "upstream_error", "provider unavailable", 502)
		stream, ok := service.GetOpsStreamError(c)
		require.True(t, ok)
		require.Equal(t, hidden, stream.SkipMonitoring)
	}
}

func TestOpsMessagesBudgetUnavailableKeepsIntendedStatus(t *testing.T) {
	setupOpsErrorLogTestQueue(t, 2)
	ops := service.NewOpsService(&ingressRejectOpsRepo{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.Use(OpsErrorLoggerMiddleware(ops))
	router.POST("/v1/messages", func(c *gin.Context) {
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{Kind: string(service.LaneBudgetExceededReason)}})
		c.Header("Content-Type", "text/event-stream")
		c.String(http.StatusOK, ": ping\n\n")
		(&GatewayHandler{}).handleFailoverExhausted(c, &service.UpstreamFailoverError{
			StatusCode: 503, ClientStatusCode: 503, Reason: service.LaneBudgetExceededReason,
		}, service.PlatformAntigravity, true)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, int64(1), OpsErrorLogQueueLength())
	entry := (<-opsErrorLogQueue).entry
	require.Equal(t, http.StatusServiceUnavailable, entry.StatusCode)
	require.Equal(t, "routing", entry.ErrorPhase)
	require.Nil(t, entry.UpstreamStatusCode)
}

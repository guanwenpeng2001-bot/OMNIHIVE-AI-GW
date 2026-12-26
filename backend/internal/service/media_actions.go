package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func mediaVideoContentProxyURL(c *gin.Context, taskID string) string {
	if c == nil || c.Request == nil || c.Request.URL == nil || strings.TrimSpace(taskID) == "" {
		return ""
	}
	pathPrefix := ""
	if strings.HasPrefix(c.Request.URL.Path, "/v1/") {
		pathPrefix = "/v1"
	}
	return pathPrefix + "/videos/" + url.PathEscape(strings.Trim(taskID, "/")) + "/content"
}

func mediaTaskE2EDuration(createdAt string, discoveredAt time.Time) time.Duration {
	createdAt = strings.TrimSpace(createdAt)
	if createdAt == "" {
		return 0
	}
	created, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		if created, err = time.Parse(time.RFC3339, createdAt); err != nil {
			return 0
		}
	}
	if discoveredAt.IsZero() {
		discoveredAt = time.Now()
	}
	if d := discoveredAt.Sub(created); d > 0 {
		return d
	}
	return 0
}

func mediaVideoResolutionFromSize(size string) string {
	size = strings.ToLower(strings.TrimSpace(size))
	if size == "" {
		return ""
	}
	var width, height int
	if _, err := fmt.Sscanf(size, "%dx%d", &width, &height); err != nil || width <= 0 || height <= 0 {
		return ""
	}
	shortSide := width
	if height < shortSide {
		shortSide = height
	}
	switch {
	case shortSide <= 480:
		return VideoBillingResolution480P
	case shortSide <= 720:
		return VideoBillingResolution720P
	default:
		return VideoBillingResolution1080P
	}
}

func mediaTaskPendingBillingKey(prefix, taskID string, userID, apiKeyID int64) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || userID <= 0 || apiKeyID <= 0 {
		return ""
	}
	return prefix + fmt.Sprintf("%d:%d:%s", userID, apiKeyID, taskID)
}

func mediaModerationBody(prompt string, imageURLs []string, uploads []OpenAIImagesUpload) []byte {
	payload := map[string]any{}
	if prompt := strings.TrimSpace(prompt); prompt != "" {
		payload["prompt"] = prompt
	}
	images := make([]map[string]string, 0, len(imageURLs)+len(uploads))
	for _, imageURL := range imageURLs {
		if imageURL = strings.TrimSpace(imageURL); imageURL != "" {
			images = append(images, map[string]string{"image_url": imageURL})
		}
	}
	for _, upload := range uploads {
		if dataURL := upload.ModerationDataURL(); dataURL != "" {
			images = append(images, map[string]string{"image_url": dataURL})
		}
	}
	if len(images) > 0 {
		payload["images"] = images
	}
	if len(payload) == 0 {
		return nil
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return body
}

func mediaActionHTTPStatusFailoverable(statusCode int) bool {
	switch {
	case statusCode == http.StatusUnauthorized,
		statusCode == http.StatusPaymentRequired,
		statusCode == http.StatusTooManyRequests,
		statusCode == http.StatusRequestTimeout,
		statusCode >= 500:
		return true
	default:
		return false
	}
}

func mediaActionErrorType(statusCode int) string {
	switch statusCode {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusNotFound:
		return "not_found_error"
	case http.StatusTooManyRequests:
		return "rate_limit_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusForbidden:
		return "permission_error"
	case http.StatusPaymentRequired:
		return "billing_error"
	default:
		return "upstream_error"
	}
}

func appendMediaActionUpstreamErrorEvent(c *gin.Context, account *Account, statusCode int, requestIDHeader, kind, message, detail string) {
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: statusCode,
		UpstreamRequestID:  requestIDHeader,
		Kind:               kind,
		Message:            message,
		Detail:             detail,
	})
}

func writeMediaActionErrorResponse(c *gin.Context, statusCode int, errType, message string) {
	if c == nil || c.Writer == nil || c.Writer.Written() {
		return
	}
	c.JSON(statusCode, gin.H{
		"error": gin.H{
			"type":    strings.TrimSpace(errType),
			"message": strings.TrimSpace(message),
		},
	})
}

func mediaVideoSucceededWithURL(statusBody []byte) bool {
	if len(statusBody) == 0 || !gjson.ValidBytes(statusBody) {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(gjson.GetBytes(statusBody, "status").String()), "succeeded") {
		return false
	}
	return strings.TrimSpace(gjson.GetBytes(statusBody, "content.video_url").String()) != ""
}

func (s *OpenAIGatewayService) handleMediaActionHTTPError(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, billingModel string) (*OpenAIForwardResult, error) {
	respBody, upstreamMsg := s.readOpenAIUpstreamError(resp)
	if failoverErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, respBody, upstreamMsg, billingModel); failoverErr != nil {
		return nil, failoverErr
	}
	return s.handleCompatErrorResponse(resp, c, account, writeOpenAIEmbeddingsError, billingModel)
}

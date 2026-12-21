package service

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultMaxDownstreamRetryAfterSeconds caps upstream Retry-After values
// forwarded to downstream clients so multi-hour/multi-day provider quotas do
// not stall client fallback chains. Internal account cooldowns remain uncapped.
const DefaultMaxDownstreamRetryAfterSeconds = 300

const maxAcceptedUpstreamRetryAfterDuration = 7 * 24 * time.Hour

// ParseHTTPHeaderRetryAfterResetAt parses an upstream HTTP Retry-After header
// (either delta-seconds or RFC 7231 HTTP-date) into an uncapped future Unix
// reset timestamp for internal account cooldown tracking.
func ParseHTTPHeaderRetryAfterResetAt(headers http.Header) *int64 {
	if headers == nil {
		return nil
	}
	raw := strings.TrimSpace(headers.Get("Retry-After"))
	if raw == "" || len(raw) > 128 || strings.ContainsAny(raw, "\r\n") {
		return nil
	}
	now := time.Now()
	if isASCIIDigits(raw) {
		seconds, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || seconds == 0 {
			return nil
		}
		delay := min(time.Duration(seconds)*time.Second, maxAcceptedUpstreamRetryAfterDuration)
		ts := now.Add(delay).Unix()
		return &ts
	}
	retryAt, err := http.ParseTime(raw)
	if err != nil || !retryAt.After(now) {
		return nil
	}
	// Very long cooldowns are still a structured rate-limit signal; cap them
	// instead of discarding them so they are not mistaken for a bare 429.
	if limit := now.Add(maxAcceptedUpstreamRetryAfterDuration); retryAt.After(limit) {
		retryAt = limit
	}
	ts := retryAt.Unix()
	return &ts
}

// ClampDownstreamRetryAfter validates an upstream Retry-After header and clamps
// it to maxSeconds (defaulting to DefaultMaxDownstreamRetryAfterSeconds when
// maxSeconds <= 0). Invalid, oversized, or past-date headers return an empty
// string.
func ClampDownstreamRetryAfter(headers http.Header, maxSeconds int) string {
	if headers == nil {
		return ""
	}
	raw := strings.TrimSpace(headers.Get("Retry-After"))
	if raw == "" || len(raw) > 128 || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	if maxSeconds <= 0 {
		maxSeconds = DefaultMaxDownstreamRetryAfterSeconds
	}
	maxDur := time.Duration(maxSeconds) * time.Second
	if isASCIIDigits(raw) {
		seconds, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return ""
		}
		if seconds > uint64(maxSeconds) {
			return strconv.Itoa(maxSeconds)
		}
		return raw
	}
	retryAt, err := http.ParseTime(raw)
	if err != nil {
		return ""
	}
	remaining := time.Until(retryAt)
	if remaining <= 0 {
		return ""
	}
	if remaining > maxDur {
		return strconv.Itoa(maxSeconds)
	}
	return raw
}

func isASCIIDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

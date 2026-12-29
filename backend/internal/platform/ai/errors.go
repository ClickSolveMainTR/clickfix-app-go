package ai

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind classifies a failed provider call so callers can decide whether
// and when to retry, and so usage records and logs carry one vocabulary
// whatever the provider (CF-272, docs/AI-KATMANI.md). It does not replace
// the sentinel errors above: errors.Is(err, ErrUnavailable) and NotAccepted
// keep working; KindOf is an additional, read-only view of the same error.
type ErrorKind string

// Error kinds. The values follow messora-app-go modules/ai/errors.go so the
// two products report provider failures the same way.
const (
	// KindRateLimited: retry after RetryAfterOf (or with backoff when 0).
	KindRateLimited ErrorKind = "rate_limited"
	// KindQuotaExceeded: the provider account is out of credit or over a
	// spend limit; do not retry.
	KindQuotaExceeded ErrorKind = "quota_exceeded"
	// KindAuth: the key is invalid or lacks access; do not retry.
	KindAuth ErrorKind = "auth"
	// KindOverloaded: the provider is temporarily overloaded; retry with backoff.
	KindOverloaded ErrorKind = "overloaded"
	// KindUnavailable: network failure, timeout or a 5xx; the outcome may be
	// unknown (see NotAccepted). Retry only where replay is safe.
	KindUnavailable ErrorKind = "unavailable"
	// KindBadRequest: the request was rejected; do not retry unchanged.
	KindBadRequest ErrorKind = "bad_request"
	// KindRefusal: the model declined to answer; do not retry.
	KindRefusal ErrorKind = "refusal"
	// KindTruncated: the answer hit the output limit.
	KindTruncated ErrorKind = "truncated"
	// KindInvalidOutput: the output did not match the schema or the guard.
	KindInvalidOutput ErrorKind = "invalid_output"
	// KindNotConfigured: no usable provider, key, model or price.
	KindNotConfigured ErrorKind = "not_configured"
	// KindCanceled: the caller's context ended.
	KindCanceled ErrorKind = "canceled"
)

// KindOf returns the kind of a provider error ("" for nil). Errors this
// package does not recognise are KindUnavailable, the conservative class.
func KindOf(err error) ErrorKind {
	if err == nil {
		return ""
	}
	var rejected *Rejected
	if errors.As(err, &rejected) {
		return rejected.Kind()
	}
	switch {
	case errors.Is(err, ErrNotConfigured):
		return KindNotConfigured
	case errors.Is(err, ErrRefused):
		return KindRefusal
	case errors.Is(err, ErrTruncated):
		return KindTruncated
	case errors.Is(err, ErrInjection), errors.Is(err, ErrInvalidOutput), errors.Is(err, ErrTooManyRounds):
		// requestRejected unwraps to ErrInvalidOutput too, but it is our own
		// request validation: report it as a bad request.
		var local *requestRejected
		if errors.As(err, &local) {
			return KindBadRequest
		}
		return KindInvalidOutput
	case errors.Is(err, context.Canceled):
		return KindCanceled
	}
	return KindUnavailable
}

// IsRetryable reports whether the same request may succeed later. A
// transport failure (KindUnavailable without an HTTP status) is not
// retryable here: the provider may have accepted and billed the request,
// which is why the HTTP middleware never replays it either.
func IsRetryable(err error) bool {
	switch KindOf(err) {
	case KindRateLimited, KindOverloaded:
		return true
	case KindUnavailable:
		var rejected *Rejected
		return errors.As(err, &rejected)
	}
	return false
}

// RetryAfterOf is the delay the provider asked for (0 = unknown).
func RetryAfterOf(err error) time.Duration {
	var rejected *Rejected
	if errors.As(err, &rejected) {
		return rejected.RetryAfter
	}
	return 0
}

// Kind classifies an explicit upstream rejection by its status and, where
// the provider names one, its error type (Detail starts with "type: ").
func (e *Rejected) Kind() ErrorKind {
	typ, _, _ := strings.Cut(e.Detail, ":")
	switch strings.TrimSpace(typ) {
	case "rate_limit_error", "rate_limit_exceeded":
		return KindRateLimited
	case "overloaded_error":
		return KindOverloaded
	case "authentication_error", "permission_error", "invalid_api_key":
		return KindAuth
	case "insufficient_quota", "billing_error":
		return KindQuotaExceeded
	}
	switch {
	case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden:
		return KindAuth
	case e.Status == http.StatusPaymentRequired:
		return KindQuotaExceeded
	case e.Status == http.StatusTooManyRequests:
		return KindRateLimited
	case e.Status == 529 || e.Status == http.StatusServiceUnavailable:
		return KindOverloaded
	case e.Status >= 500:
		return KindUnavailable
	case e.Status >= 400:
		return KindBadRequest
	}
	return KindUnavailable
}

// retryAfter parses a Retry-After header (seconds or an HTTP date), bounded
// to ten minutes so a hostile value cannot park a worker.
func retryAfter(h http.Header, now time.Time) time.Duration {
	if h == nil {
		return 0
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	var d time.Duration
	if s, err := strconv.ParseFloat(v, 64); err == nil && s >= 0 {
		d = time.Duration(s * float64(time.Second))
	} else if t, err := http.ParseTime(v); err == nil && t.After(now) {
		d = t.Sub(now)
	}
	return min(d, 10*time.Minute)
}

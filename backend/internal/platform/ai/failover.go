package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Rejected is an explicit upstream rejection, before any response stream was accepted.
// Ambiguous transport failures deliberately do not match it.
// Rejected is a non-retryable upstream answer. Detail carries the provider's
// error type and message (never request content) for logs and run records.
type Rejected struct {
	Status int
	Detail string
	// RetryAfter is the provider's Retry-After on the final answer (0 = none).
	RetryAfter time.Duration
}

func (e *Rejected) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("ai: upstream rejected (HTTP %d)", e.Status)
	}
	return fmt.Sprintf("ai: upstream rejected (HTTP %d): %s", e.Status, e.Detail)
}
func (e *Rejected) Unwrap() error { return ErrUnavailable }

// Fallback is a provider tried after the one before it in a Failover chain:
// Model is the model asked from it, Name its provider name for Route.Restrict.
type Fallback struct {
	Provider Provider
	Model    string
	Name     string
}

// Failover ports Laravel's ordered provider chain, restricted to explicit transient
// rejection. Refusals and output guard failures cannot be bypassed using another model.
// After Primary each fallback is tried in order, only while the one before it
// rejected the call as overloaded (429, 503, 529) and, for a stream, before
// any text was emitted (CF-272).
type Failover struct {
	Primary   Provider
	Fallbacks []Fallback
}

func canFailover(err error) bool {
	var rejection *Rejected
	return errors.As(err, &rejection) && (rejection.Status == 429 || rejection.Status == 503 || rejection.Status == 529)
}

func (f *Failover) Generate(ctx context.Context, req Request) (Result, error) {
	out, err := f.Primary.Generate(ctx, req)
	for _, next := range f.Fallbacks {
		if !canFailover(err) || next.Provider == nil {
			break
		}
		req.Model = next.Model
		out, err = next.Provider.Generate(ctx, req)
	}
	return out, err
}

func (f *Failover) Stream(ctx context.Context, req Request, emit Delta) (Result, error) {
	emitted := false
	wrapped := func(s string) error {
		emitted = true
		if emit != nil {
			return emit(s)
		}
		return nil
	}
	out, err := f.Primary.Stream(ctx, req, wrapped)
	for _, next := range f.Fallbacks {
		if emitted || !canFailover(err) || next.Provider == nil {
			break
		}
		req.Model = next.Model
		out, err = next.Provider.Stream(ctx, req, wrapped)
	}
	return out, err
}

// approved is the chain with the approved fallbacks only (TMS-72): a fallback
// without a name counts as not approved. With none left it is the primary.
func (f *Failover) approved(names []string) Provider {
	kept := make([]Fallback, 0, len(f.Fallbacks))
	for _, next := range f.Fallbacks {
		if slices.Contains(names, next.Name) {
			kept = append(kept, next)
		}
	}
	switch {
	case len(kept) == 0:
		return f.Primary
	case len(kept) == len(f.Fallbacks):
		return f
	}
	return &Failover{Primary: f.Primary, Fallbacks: kept}
}

// NotAccepted identifies failures for which no provider request was accepted.
func NotAccepted(err error) bool {
	var rejected *Rejected
	var local *requestRejected
	return errors.As(err, &local) || errors.Is(err, ErrNotConfigured) || errors.As(err, &rejected)
}

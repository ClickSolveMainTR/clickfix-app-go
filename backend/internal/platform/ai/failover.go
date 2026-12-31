package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// Failover ports Laravel's ordered provider chain, restricted to failures of
// the provider itself. Refusals, rejected requests and output guard failures
// cannot be bypassed using another model. After Primary each fallback is tried
// in order, only while the one before it could not serve the call (canFailover)
// and, for a stream, before any text was emitted (CF-272).
//
// While a fallback is left, an attempt may use only attemptShare of the time
// the call has left, so a provider that hangs cannot use up the reply's whole
// deadline (MCF-17). A stream that has emitted text keeps all of it.
type Failover struct {
	Primary   Provider
	Fallbacks []Fallback
}

// attemptShare is the part of the remaining time one attempt gets while
// another provider is still to come: of a 20 s reply the primary has 12 s, one
// fallback the other 8 s.
const attemptShare = 0.6

// canFailover reports that the provider could not serve the call: an explicit
// 429, 500, 502, 503, 504 or 529, a connection failure or a timeout.
//
// After a timeout or a lost connection the provider may still have processed
// the request, so one answer is now and then paid for twice. That is accepted
// on purpose (MCF-17): the customer gets an answer. The HTTP middleware still
// never replays such a request to the same provider.
func canFailover(err error) bool {
	var rejection *Rejected
	if errors.As(err, &rejection) {
		switch rejection.Status {
		case 429, 500, 502, 503, 504, 529:
			return true
		}
		return false
	}
	return errors.Is(err, ErrUnavailable)
}

func (f *Failover) Generate(ctx context.Context, req Request) (Result, error) {
	return f.run(ctx, req, func(ctx context.Context, p Provider, req Request, _ func()) (Result, error) {
		return p.Generate(ctx, req)
	})
}

func (f *Failover) Stream(ctx context.Context, req Request, emit Delta) (Result, error) {
	return f.run(ctx, req, func(ctx context.Context, p Provider, req Request, commit func()) (Result, error) {
		return p.Stream(ctx, req, func(s string) error {
			commit()
			if emit != nil {
				return emit(s)
			}
			return nil
		})
	})
}

// run tries the providers in order. An attempt calls commit when its answer
// reached the user: from then on it has no time share and no successor.
func (f *Failover) run(ctx context.Context, req Request, attempt func(context.Context, Provider, Request, func()) (Result, error)) (Result, error) {
	chain := append([]Fallback{{Provider: f.Primary, Model: req.Model}}, f.Fallbacks...)
	unanswered := false // an attempt ended without telling whether it was processed
	for i, link := range chain {
		last := i == len(chain)-1 || chain[i+1].Provider == nil
		req.Model = link.Model
		committed := false
		attemptCtx, cancel := context.WithCancel(ctx)
		var timer *time.Timer
		if deadline, ok := ctx.Deadline(); ok && !last {
			timer = time.AfterFunc(time.Duration(float64(time.Until(deadline))*attemptShare), cancel)
		}
		out, err := attempt(attemptCtx, link.Provider, req, func() {
			committed = true
			if timer != nil {
				timer.Stop()
			}
		})
		if timer != nil {
			timer.Stop()
		}
		// Our share ended the attempt, not the caller.
		if err != nil && attemptCtx.Err() != nil && ctx.Err() == nil && !committed {
			err = fmt.Errorf("%w: attempt timed out: %w", ErrUnavailable, context.DeadlineExceeded)
		}
		cancel()
		if err != nil && unanswered && NotAccepted(err) {
			// Metering must not read this as "nothing was processed".
			err = fmt.Errorf("%w: %v after an unanswered attempt", ErrUnavailable, err)
		}
		if last || committed || ctx.Err() != nil || !canFailover(err) {
			return out, err
		}
		unanswered = unanswered || !NotAccepted(err)
		slog.WarnContext(ctx, "ai_failover", "from_model", link.Model, "to", chain[i+1].Name, "to_model", chain[i+1].Model, "error_kind", KindOf(err), "run_uuid", req.TraceID)
	}
	return Result{}, ErrUnavailable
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

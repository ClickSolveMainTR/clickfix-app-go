package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// CF-272: one error vocabulary over the existing sentinels.
func TestKindOf(t *testing.T) {
	for _, tc := range []struct {
		err       error
		kind      ErrorKind
		retryable bool
	}{
		{nil, "", false},
		{&Rejected{Status: 429}, KindRateLimited, true},
		{&Rejected{Status: 429, Detail: "insufficient_quota: You exceeded your current quota"}, KindQuotaExceeded, false},
		{&Rejected{Status: 529, Detail: "overloaded_error: Overloaded"}, KindOverloaded, true},
		{&Rejected{Status: 503}, KindOverloaded, true},
		{&Rejected{Status: 401}, KindAuth, false},
		{&Rejected{Status: 400, Detail: "invalid_request_error: bad"}, KindBadRequest, false},
		{&Rejected{Status: 500}, KindUnavailable, true},
		{fmt.Errorf("%w: %w", ErrUnavailable, errors.New("connection reset")), KindUnavailable, false},
		{ErrNotConfigured, KindNotConfigured, false},
		{ErrRefused, KindRefusal, false},
		{ErrTruncated, KindTruncated, false},
		{ErrInvalidOutput, KindInvalidOutput, false},
		{&requestRejected{}, KindBadRequest, false},
		{ErrInjection, KindInvalidOutput, false},
		{context.Canceled, KindCanceled, false},
	} {
		if got := KindOf(tc.err); got != tc.kind {
			t.Errorf("KindOf(%v) = %q, want %q", tc.err, got, tc.kind)
		}
		if got := IsRetryable(tc.err); got != tc.retryable {
			t.Errorf("IsRetryable(%v) = %v, want %v", tc.err, got, tc.retryable)
		}
	}
	// The sentinels still match: callers that use errors.Is are unchanged.
	if !errors.Is(&Rejected{Status: 429}, ErrUnavailable) || !NotAccepted(&Rejected{Status: 429}) {
		t.Fatal("Rejected no longer unwraps to ErrUnavailable")
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	h := http.Header{}
	if retryAfter(h, now) != 0 || retryAfter(nil, now) != 0 {
		t.Fatal("empty header")
	}
	h.Set("Retry-After", "2.5")
	if got := retryAfter(h, now); got != 2500*time.Millisecond {
		t.Fatalf("seconds: %v", got)
	}
	h.Set("Retry-After", now.Add(30*time.Second).Format(http.TimeFormat))
	if got := retryAfter(h, now); got != 30*time.Second {
		t.Fatalf("date: %v", got)
	}
	h.Set("Retry-After", "86400")
	if got := retryAfter(h, now); got != 10*time.Minute {
		t.Fatalf("bound: %v", got)
	}
}

type memorySink struct {
	mu      sync.Mutex
	records []CallRecord
}

func (m *memorySink) RecordCall(_ context.Context, r CallRecord) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records = append(m.records, r)
}

// A rejected request carries its kind and Retry-After, and is recorded once.
func TestRejectedCallIsRecorded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	}))
	defer server.Close()
	sink := &memorySink{}
	p := NewOpenAI("fake", server.URL, "")
	p.Kind = ProviderAnthropic
	p.BaseURL = server.URL
	p.Usage = sink
	ctx := WithCallScope(context.Background(), 42, "reply")
	_, err := p.Generate(ctx, Request{TraceID: "t1", Model: "m", MaxTokens: 10, Turns: []Turn{{Role: "user", Text: "hi"}}})
	if KindOf(err) != KindAuth || RetryAfterOf(err) != 7*time.Second || IsRetryable(err) {
		t.Fatalf("err %v kind %q after %v", err, KindOf(err), RetryAfterOf(err))
	}
	if len(sink.records) != 1 {
		t.Fatalf("records: %+v", sink.records)
	}
	r := sink.records[0]
	if r.TraceID != "t1" || r.Organization != 42 || r.Purpose != "reply" || r.Provider != ProviderAnthropic || r.Model != "m" || r.ErrorKind != KindAuth || r.Stream {
		t.Fatalf("record: %+v", r)
	}
}

// Every streamed call is recorded with the provider's usage, also when the
// output is then rejected; a provider without a key records nothing.
func TestStreamCallIsRecorded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"length\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":4}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	sink := &memorySink{}
	p := NewOpenAI("fake", server.URL, "")
	p.Usage = sink
	_, err := p.Stream(context.Background(), Request{TraceID: "t2", Model: "gpt", Turns: []Turn{{Role: "user", Text: "hi"}}}, nil)
	if !errors.Is(err, ErrTruncated) || len(sink.records) != 1 {
		t.Fatalf("err %v records %+v", err, sink.records)
	}
	r := sink.records[0]
	if !r.Stream || r.InputTokens != 9 || r.OutputTokens != 4 || !r.FinalUsage || r.ErrorKind != KindTruncated || r.Organization != 0 {
		t.Fatalf("record: %+v", r)
	}
	none := NewOpenAI("", server.URL, "")
	none.Usage = sink
	if _, err := none.Stream(context.Background(), Request{Model: "gpt", Turns: []Turn{{Role: "user", Text: "hi"}}}, nil); !errors.Is(err, ErrNotConfigured) || len(sink.records) != 1 {
		t.Fatalf("unconfigured provider recorded: %v %d", err, len(sink.records))
	}
}

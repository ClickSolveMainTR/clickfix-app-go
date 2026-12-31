package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// streamer emits text before it fails, like a stream cut off half way.
type streamer struct {
	fakeProvider
	text string
}

func (p *streamer) Stream(ctx context.Context, r Request, emit Delta) (Result, error) {
	if p.text != "" && emit != nil {
		_ = emit(p.text)
	}
	return p.Generate(ctx, r)
}

// CF-272, MCF-17: the chain goes on to the next provider only when the one
// before it could not serve the call, each with its own model.
func TestFailoverChainGoesInOrder(t *testing.T) {
	overloaded := &Rejected{Status: 529}
	for _, tc := range []struct {
		name   string
		errs   []error
		calls  []int
		answer string
	}{
		{"primary answers", []error{nil, nil, nil}, []int{1, 0, 0}, "0"},
		{"first fallback answers", []error{overloaded, nil, nil}, []int{1, 1, 0}, "1"},
		{"second fallback answers", []error{&Rejected{Status: 429}, &Rejected{Status: 503}, nil}, []int{1, 1, 1}, "2"},
		{"a refusal stops the chain", []error{overloaded, ErrRefused, nil}, []int{1, 1, 0}, ""},
		{"an unclear failure goes on", []error{ErrUnavailable, &Rejected{Status: 502}, nil}, []int{1, 1, 1}, "2"},
		{"a rejected request stops the chain", []error{&Rejected{Status: 400}, nil, nil}, []int{1, 0, 0}, ""},
		{"all overloaded", []error{overloaded, overloaded, overloaded}, []int{1, 1, 1}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := make([]*fakeProvider, 3)
			for i := range p {
				p[i] = &fakeProvider{err: tc.errs[i]}
				if tc.errs[i] == nil {
					p[i].result = Result{Text: string(rune('0' + i))}
				}
			}
			f := &Failover{Primary: p[0], Fallbacks: []Fallback{{Provider: p[1], Model: "m1"}, {Provider: p[2], Model: "m2"}}}
			for _, stream := range []bool{false, true} {
				for _, x := range p {
					x.calls = 0
				}
				var out Result
				var err error
				if stream {
					out, err = f.Stream(context.Background(), Request{Model: "m0"}, nil)
				} else {
					out, err = f.Generate(context.Background(), Request{Model: "m0"})
				}
				for i := range p {
					if p[i].calls != tc.calls[i] {
						t.Fatalf("stream %v: calls %d %d %d", stream, p[0].calls, p[1].calls, p[2].calls)
					}
				}
				if out.Text != tc.answer || (tc.answer == "") != (err != nil) {
					t.Fatalf("stream %v: %q, %v", stream, out.Text, err)
				}
			}
		})
	}
}

// Text already shown to the user is never followed by another provider's.
func TestFailoverChainStopsAfterText(t *testing.T) {
	first := &streamer{fakeProvider: fakeProvider{err: &Rejected{Status: 529}}, text: "Mer"}
	second := &fakeProvider{result: Result{Text: "Merhaba"}}
	f := &Failover{Primary: &fakeProvider{err: &Rejected{Status: 429}}, Fallbacks: []Fallback{{Provider: first}, {Provider: second}}}
	got := ""
	if _, err := f.Stream(context.Background(), Request{}, func(s string) error { got += s; return nil }); err == nil || second.calls != 0 || got != "Mer" {
		t.Fatalf("err %v, second calls %d, text %q", err, second.calls, got)
	}
}

// Each fallback asks for its own model.
func TestFailoverChainModels(t *testing.T) {
	var asked []string
	rec := func(err error) Provider {
		return providerFunc(func(r Request) (Result, error) { asked = append(asked, r.Model); return Result{}, err })
	}
	f := &Failover{Primary: rec(&Rejected{Status: 429}), Fallbacks: []Fallback{{Provider: rec(&Rejected{Status: 429}), Model: "b"}, {Provider: rec(nil), Model: "c"}}}
	if _, err := f.Generate(context.Background(), Request{Model: "a"}); err != nil || len(asked) != 3 || asked[0] != "a" || asked[1] != "b" || asked[2] != "c" {
		t.Fatalf("asked %v, %v", asked, err)
	}
}

// Restrict keeps the approved fallbacks in their order (TMS-72).
func TestRouteRestrictChain(t *testing.T) {
	a, b, c := &fakeProvider{err: &Rejected{Status: 429}}, &fakeProvider{err: &Rejected{Status: 429}}, &fakeProvider{result: Result{Text: "c"}}
	route := Route{ProviderName: ProviderAnthropic, Provider: &Failover{Primary: a, Fallbacks: []Fallback{{Provider: b, Name: "gemini"}, {Provider: c, Name: ProviderOpenAI}}}}
	got, ok := route.Restrict([]string{ProviderAnthropic, ProviderOpenAI})
	if !ok {
		t.Fatal("not ok")
	}
	if out, err := got.Provider.Generate(context.Background(), Request{}); err != nil || out.Text != "c" || b.calls != 0 || c.calls != 1 {
		t.Fatalf("%q %v, calls %d %d", out.Text, err, b.calls, c.calls)
	}
	if route.Provider.(*Failover).Fallbacks[0].Provider != b {
		t.Fatal("Restrict changed the route it was given")
	}
	if all, _ := route.Restrict([]string{ProviderAnthropic, ProviderOpenAI, "gemini"}); all.Provider != route.Provider {
		t.Fatal("a fully approved chain was copied")
	}
}

type providerFunc func(Request) (Result, error)

func (f providerFunc) Generate(_ context.Context, r Request) (Result, error) { return f(r) }
func (f providerFunc) Stream(_ context.Context, r Request, _ Delta) (Result, error) {
	return f(r)
}

// hanging is a provider that answers only when the call is given up, after
// emitting text if it has any.
type hanging struct {
	text    string
	allowed time.Duration // time left when it was called
	after   time.Duration // finishes normally after this, 0 = never
}

func (p *hanging) Generate(ctx context.Context, r Request) (Result, error) {
	return p.Stream(ctx, r, nil)
}

func (p *hanging) Stream(ctx context.Context, _ Request, emit Delta) (Result, error) {
	if deadline, ok := ctx.Deadline(); ok {
		p.allowed = time.Until(deadline)
	}
	if p.text != "" && emit != nil {
		_ = emit(p.text)
	}
	var done <-chan time.Time
	if p.after > 0 {
		done = time.After(p.after)
	}
	select {
	case <-done:
		return Result{Text: p.text}, nil
	case <-ctx.Done():
		return Result{}, providerError(ctx.Err())
	}
}

// MCF-17: a primary that hangs leaves time for the fallback.
func TestFailoverLeavesTimeForTheFallback(t *testing.T) {
	for _, stream := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		second := &fakeProvider{result: Result{Text: "ok"}}
		f := &Failover{Primary: &hanging{}, Fallbacks: []Fallback{{Provider: second, Model: "b"}}}
		var out Result
		var err error
		if stream {
			out, err = f.Stream(ctx, Request{Model: "a"}, nil)
		} else {
			out, err = f.Generate(ctx, Request{Model: "a"})
		}
		deadline, _ := ctx.Deadline()
		left := time.Until(deadline)
		cancel()
		if err != nil || out.Text != "ok" || second.calls != 1 || left < 100*time.Millisecond {
			t.Fatalf("stream %v: %q %v, calls %d, %s left", stream, out.Text, err, second.calls, left)
		}
	}
}

// The last provider has all the time that is left, and the caller's own
// timeout or cancellation starts no further attempt.
func TestFailoverEndsWithTheCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	last := &hanging{}
	f := &Failover{Primary: &fakeProvider{err: &Rejected{Status: 502}}, Fallbacks: []Fallback{{Provider: last}}}
	if _, err := f.Generate(ctx, Request{}); !errors.Is(err, ErrUnavailable) || ctx.Err() == nil || last.allowed < 150*time.Millisecond {
		t.Fatalf("err %v, last provider had %s", err, last.allowed)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	second := &fakeProvider{}
	f = &Failover{Primary: &hanging{}, Fallbacks: []Fallback{{Provider: second}}}
	if _, err := f.Generate(canceled, Request{}); err == nil || second.calls != 0 {
		t.Fatalf("err %v, second calls %d", err, second.calls)
	}
}

// A stream that has shown text is not cut at its time share.
func TestFailoverStreamKeepsItsTimeAfterText(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	second := &fakeProvider{result: Result{Text: "ok"}}
	f := &Failover{Primary: &hanging{text: "Merhaba", after: 300 * time.Millisecond}, Fallbacks: []Fallback{{Provider: second}}}
	if out, err := f.Stream(ctx, Request{}, nil); err != nil || out.Text != "Merhaba" || second.calls != 0 {
		t.Fatalf("%q %v, second calls %d", out.Text, err, second.calls)
	}
}

// Metering keeps the possible cost of an attempt nobody answered.
func TestFailoverRemembersAnUnansweredAttempt(t *testing.T) {
	rejected := &fakeProvider{err: &Rejected{Status: 503}}
	f := &Failover{Primary: &fakeProvider{err: ErrUnavailable}, Fallbacks: []Fallback{{Provider: rejected}}}
	if _, err := f.Generate(context.Background(), Request{}); !errors.Is(err, ErrUnavailable) || NotAccepted(err) {
		t.Fatalf("unanswered attempt forgotten: %v", err)
	}
	f = &Failover{Primary: rejected, Fallbacks: []Fallback{{Provider: rejected}}}
	if _, err := f.Generate(context.Background(), Request{}); !NotAccepted(err) {
		t.Fatalf("two explicit rejections cost nothing: %v", err)
	}
}

// Over HTTP: a 502, a 504, a closed connection and an answer cut half way all
// reach the fallback; every attempt is its own usage record.
func TestFailoverOverHTTP(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"yedek"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`))
	}))
	defer good.Close()
	hijack := func(w http.ResponseWriter, head string) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_, _ = conn.Write([]byte(head))
			_ = conn.Close()
		}
	}
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		want    string
	}{
		"502":    {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) }, "yedek"},
		"504":    {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(504) }, "yedek"},
		"closed": {func(w http.ResponseWriter, _ *http.Request) { hijack(w, "") }, "yedek"},
		"cut half way": {func(w http.ResponseWriter, _ *http.Request) {
			hijack(w, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"choices\":[")
		}, "yedek"},
		"rejected call": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			bad := httptest.NewServer(tc.handler)
			defer bad.Close()
			usage := &memorySink{}
			provider := func(url string) *HTTPProvider {
				p := NewOpenAI("k", url, "")
				p.Usage = usage
				return p
			}
			f := &Failover{Primary: provider(bad.URL), Fallbacks: []Fallback{{Provider: provider(good.URL), Model: "b"}}}
			out, err := f.Generate(context.Background(), Request{Model: "a", Turns: []Turn{{Role: "user", Text: "Merhaba"}}})
			if out.Text != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("%q %v", out.Text, err)
			}
			want := []string{"a"}
			if tc.want != "" {
				want = append(want, "b")
			}
			models := []string{}
			for _, r := range usage.records {
				models = append(models, r.Model)
			}
			if !slices.Equal(models, want) {
				t.Fatalf("usage records %v, want %v", models, want)
			}
		})
	}
}

package ai

import (
	"context"
	"testing"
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

// CF-272: the chain goes on to the next provider only after an explicit
// overload of the one before it, each with its own model.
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
		{"an unclear failure stops the chain", []error{ErrUnavailable, nil, nil}, []int{1, 0, 0}, ""},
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

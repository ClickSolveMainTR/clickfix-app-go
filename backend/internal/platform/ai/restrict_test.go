package ai

import (
	"context"
	"testing"
)

func TestRouteRestrict(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approved []string
		ok       bool
		fallback int
	}{
		{"none", []string{}, false, 0},
		{"only the fallback", []string{ProviderOpenAI}, false, 0},
		{"only the primary", []string{ProviderAnthropic}, true, 0},
		{"both", []string{ProviderAnthropic, ProviderOpenAI}, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary, secondary := &fakeProvider{err: &Rejected{Status: 429}}, &fakeProvider{}
			route := Route{ProviderName: ProviderAnthropic, Provider: &Failover{Primary: primary, Fallbacks: []Fallback{{Provider: secondary, Name: ProviderOpenAI}}}}
			got, ok := route.Restrict(tc.approved)
			if ok != tc.ok {
				t.Fatalf("ok = %v", ok)
			}
			if !ok {
				return
			}
			_, _ = got.Provider.Generate(context.Background(), Request{})
			if primary.calls != 1 || secondary.calls != tc.fallback {
				t.Fatalf("calls = %d, %d", primary.calls, secondary.calls)
			}
		})
	}
	unnamed := Route{ProviderName: ProviderAnthropic, Provider: &Failover{Primary: &fakeProvider{}, Fallbacks: []Fallback{{Provider: &fakeProvider{}}}}}
	if got, _ := unnamed.Restrict([]string{ProviderAnthropic, ProviderOpenAI}); got.Provider == unnamed.Provider {
		t.Fatal("a fallback without a name was kept")
	}
}

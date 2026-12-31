package aisystem

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

// chainLink is one entry of AI_<TASK>_FALLBACKS (CF-272 step 6).
type chainLink struct {
	fallback          ai.Fallback
	inPrice, outPrice int64
}

// parseFallbacks reads AI_<TASK>_FALLBACKS: an ordered, comma separated list
// of provider:model:input_price_micros:output_price_micros, for example
// "openai:gpt-5-mini:250000:2000000,gemini:gemini-2.5-flash:300000:2500000".
// Each entry needs its provider configured (its API key set) and both
// prices, so a fallback is never billed below its cost; an entry that
// misses either is skipped and named in skipped, the others keep their
// order. A malformed entry fails the whole list: the task then keeps the
// single fallback of AI_<TASK>_FALLBACK_MODEL as before.
func parseFallbacks(spec string, providers map[string]ai.Provider) (links []chainLink, skipped []string, err error) {
	for _, raw := range strings.Split(spec, ",") {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, ":")
		if len(parts) != 4 {
			return nil, nil, fmt.Errorf("fallback %q: want provider:model:input_price:output_price", entry)
		}
		name, model := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if name == "" || model == "" {
			return nil, nil, fmt.Errorf("fallback %q: provider and model are required", entry)
		}
		in, errIn := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		out, errOut := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
		if errIn != nil || errOut != nil {
			return nil, nil, fmt.Errorf("fallback %q: prices must be whole micros", entry)
		}
		p, ok := providers[name]
		if !ok || p == nil || in < 1 || out < 1 || in > maxPrice || out > maxPrice {
			skipped = append(skipped, name+":"+model)
			continue
		}
		links = append(links, chainLink{fallback: ai.Fallback{Provider: p, Model: model, Name: name}, inPrice: in, outPrice: out})
	}
	return links, skipped, nil
}

// withFallbacks puts the AI_<TASK>_FALLBACKS chain behind the route's own
// provider. in and out are the task's own prices; the route is billed at the
// highest price of the chain and loses its cache prices, as with the single
// fallback. Any problem leaves the route as it is and is logged.
func withFallbacks(task string, route ai.Route, spec string, providers map[string]ai.Provider, in, out int64) ai.Route {
	links, skipped, err := parseFallbacks(spec, providers)
	if len(skipped) > 0 {
		slog.Warn("ai_fallbacks_skipped", "task", task, "entries", skipped)
	}
	switch {
	case err != nil:
		slog.Warn("ai_fallbacks_invalid", "task", task, "error", err)
		return route
	case in < 1 || out < 1:
		// Without the task's own prices the chain's cost is unknown.
		slog.Warn("ai_fallbacks_need_task_prices", "task", task)
		return route
	case len(links) == 0:
		return route
	}
	primary := route.Provider
	if f, ok := primary.(*ai.Failover); ok {
		primary = f.Primary // the chain replaces the single fallback
	}
	chain := &ai.Failover{Primary: primary}
	for _, l := range links {
		chain.Fallbacks = append(chain.Fallbacks, l.fallback)
		in, out = max(in, l.inPrice), max(out, l.outPrice)
	}
	route.Provider, route.InputPrice, route.OutputPrice = chain, in, out
	route.CacheReadPrice, route.CacheCreatePrice = 0, 0
	return route
}

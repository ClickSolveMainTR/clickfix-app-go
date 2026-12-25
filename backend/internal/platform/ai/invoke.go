package ai

import "context"

// Call is one model invocation through Invoke: the single path from
// product code (aicore runs, the panel assistant) to a provider (CF-272,
// docs/AI-KATMANI.md step 4). Budgets, reservations, guards and usage
// summaries stay with the callers; Invoke only labels the calls and picks
// how the provider is driven, so every caller does it the same way.
type Call struct {
	Provider Provider
	Req      Request
	// Organization (0 = platform) and Purpose label the CallRecords of
	// every provider request this call makes (WithCallScope).
	Organization int64
	Purpose      string
	// Rounds and Runner drive the tool loop when Req.Tools is not empty.
	Rounds int
	Runner ToolRunner
	// Emit streams the answer (with the tool loop). Stream without Emit
	// streams a single answer whose deltas nobody reads (aicore's
	// streamed runs).
	Emit   Delta
	Stream bool
}

// Invoke runs the call:
//   - Emit set: ChatStream (tool loop, streamed);
//   - tools: Chat (tool loop);
//   - Stream: one streamed answer;
//   - otherwise one Generate.
func Invoke(ctx context.Context, c Call) (Result, error) {
	if c.Provider == nil {
		return Result{}, ErrNotConfigured
	}
	ctx = WithCallScope(ctx, c.Organization, c.Purpose)
	switch {
	case c.Emit != nil:
		return ChatStream(ctx, c.Provider, c.Req, c.Rounds, c.Runner, c.Emit)
	case len(c.Req.Tools) > 0:
		return Chat(ctx, c.Provider, c.Req, c.Rounds, c.Runner)
	case c.Stream:
		return c.Provider.Stream(ctx, c.Req, nil)
	}
	return c.Provider.Generate(ctx, c.Req)
}

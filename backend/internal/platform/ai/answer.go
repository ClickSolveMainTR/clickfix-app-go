package ai

// AnswerRules are what a caller accepts in a model answer (CF-272,
// docs/AI-KATMANI.md step 4).
type AnswerRules struct {
	// Schema, when set, is validated against the answer text.
	Schema map[string]any
	// ToolCalls allows tool calls in the answer; without it any call is
	// treated as an injection (the public run endpoint executes none).
	ToolCalls bool
}

// CheckAnswer is the shared check of a successful provider answer, run
// by aicore and the panel assistant after Invoke returned no error. The
// order reproduces both callers' earlier checks exactly:
//
//  1. neither text nor tool calls: ErrInvalidOutput
//  2. Schema set and the text does not match: the schema error
//  3. tool calls not allowed but present: ErrInjection
//  4. the output guard (Guard)
//
// aicore validated the schema first but then replaced any error with
// ErrInvalidOutput for an empty answer, so (1) first is the same result.
func CheckAnswer(out Result, rules AnswerRules) error {
	if out.Text == "" && len(out.Calls) == 0 {
		return ErrInvalidOutput
	}
	if len(rules.Schema) > 0 {
		if err := ValidateJSON(rules.Schema, []byte(out.Text)); err != nil {
			return err
		}
	}
	if len(out.Calls) > 0 && !rules.ToolCalls {
		return ErrInjection
	}
	return Guard(out.Text)
}

// Label fills the provider and model the route used when the provider
// did not report them, as both callers did before recording a run.
func (r Route) Label(out *Result) {
	if out.Provider == "" {
		out.Provider = r.ProviderName
	}
	if out.Model == "" {
		out.Model = r.Model
	}
}

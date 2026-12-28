package model

// SummaryNoText: there was nothing to summarize, so no AI was asked.
const SummaryNoText = "no_text"

// SummaryInput asks for a summary (TMS-73).
type SummaryInput struct {
	// Locale is the language of the summary: tr or en.
	Locale string `json:"locale"`
}

// Summary is what AI made of a task, a request or a thread. It is not kept.
type Summary struct {
	// Summary is plain text; empty when Reason is set.
	Summary string `json:"summary"`
	// OpenItems are what is still to be done or was promised.
	OpenItems []string `json:"open_items"`
	// Partial: some of the text was left out, for its length or because it
	// looks like an attack.
	Partial bool    `json:"partial"`
	Reason  *string `json:"reason"`
}

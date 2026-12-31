package usecase

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	coremodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

// CF-262: what happens to the model's reply. It used to be either a full
// answer or a handoff without any fact, so a customer whose question needed
// one clarification, or was covered in part, was handed over with nothing.

// verdict is the outcome of one reply.
type verdict int

const (
	// verdictHandoff: a person answers; the customer gets a handoff message.
	verdictHandoff verdict = iota
	// verdictAnswer: the knowledge answers the message.
	verdictAnswer
	// verdictPartial: the sourced part goes to the customer, a person does
	// the rest.
	verdictPartial
	// verdictChat: a clarifying question or a courtesy. It states no fact, so
	// it needs no source, and the agent stays in the conversation.
	verdictChat
)

// maxQuestions is how many clarifying questions the agent may send in one
// conversation; after that it answers or hands over.
const maxQuestions = 2

// sendable reports whether a text may reach a customer at all: a text that
// still carries a masked value is never sent.
func sendable(text string) bool {
	return strings.TrimSpace(text) != "" && !strings.Contains(text, piiPlaceholder)
}

// decide is the rule, shared by the live reply and the simulation. grounded:
// every statement has a source (a cited public chunk, a knowledge unit or
// connected system data); cited: the source is a valid public citation.
func decide(answer model.Reply, grounded, cited bool, threshold float64) verdict {
	switch {
	case !sendable(answer.Text):
		return verdictHandoff
	case grounded && answer.Confidence >= threshold && !answer.Handoff:
		return verdictAnswer
	case cited && answer.Confidence >= threshold:
		return verdictPartial
	case !answer.Handoff && len(answer.Citations) == 0 && chatOnly(answer.Text):
		return verdictChat
	}
	return verdictHandoff
}

// handoffReason names why a reply became a handoff.
func handoffReason(answer model.Reply, grounded bool) string {
	switch {
	case answer.Handoff:
		return model.ReasonNeedsPerson
	case !grounded:
		return model.ReasonNoSource
	case !sendable(answer.Text):
		return model.ReasonUnsendable
	}
	return model.ReasonLowConfidence
}

// runFailureReason names why no usable answer came back.
func runFailureReason(err error) string {
	switch {
	case errors.Is(err, coremodel.ErrCredits), errors.Is(err, coremodel.ErrBudget), errors.Is(err, coremodel.ErrDaily):
		return model.ReasonUsageLimit
	case errors.Is(err, coremodel.ErrDisabled):
		return model.ReasonPolicyOff
	case errors.Is(err, ai.ErrInjection):
		return model.ReasonGuard
	}
	return model.ReasonUnavailable
}

// maxBrief bounds each field of a handoff's brief (characters).
const maxBrief = 300

// handoffBrief keeps the model's brief for the teammate on a job that ended as
// a handoff and drops it from any other. The run may have put the customer's
// own values back into the answer (Unmask); the brief is masked again.
func handoffBrief(answer model.Reply, handedOff bool) model.Reply {
	masker := ai.NewMasker()
	for _, field := range []*string{&answer.Need, &answer.NextStep, &answer.HandoffReason} {
		text := ""
		if handedOff {
			text = strings.TrimSpace(masker.Mask(strings.Join(strings.Fields(*field), " ")))
			if r := []rune(text); len(r) > maxBrief {
				text = strings.TrimSpace(string(r[:maxBrief-1])) + "…"
			}
		}
		*field = text
	}
	return answer
}

// handoffMessage is the part of the model's reply that may go out with the
// handoff sentence; "" sends the organization's generic notice.
func handoffMessage(answer model.Reply, v verdict) string {
	text := answer.Text
	switch {
	case v == verdictPartial:
		// Sourced like an answer (links and numbers are fine), but the rest
		// is left to a person, so it must not claim that this was done.
		if text = strings.TrimSpace(dropActionClaims(text)); utf8.RuneCountInString(text) < minHandoffMessage {
			return ""
		}
		return text
	case v == verdictChat:
		return strings.TrimSpace(text)
	case len(answer.Citations) > 0:
		// Facts whose source is unknown or too weak stay with the team; that
		// the information is missing may be said (CF-264), so that a direct
		// question is not met with silence.
		text = onlyMissingKnowledge(text)
	case !answer.Handoff:
		// CF-261: an unsourced answer the model did not mark as a handoff
		// keeps only its "I do not have this information" sentences.
		text = onlyMissingKnowledge(text)
	}
	if text = dropActionClaims(text); safeHandoffMessage(text) {
		return strings.TrimSpace(text)
	}
	return ""
}

// maxChatMessage bounds a question or courtesy.
const maxChatMessage = 600

var (
	// courtesy matches a sentence that greets, thanks, apologizes or says
	// why a question follows.
	courtesy = regexp.MustCompile(`(^|[^\p{L}])(merhaba|selam|günaydın|iyi (günler|akşamlar|geceler|çalışmalar|haftalar)|kolay gelsin|hoş geldiniz|teşekkür|rica eder|ne demek|üzgün|üzüldü|özür|geçmiş olsun|kusura bakmayın|anlıyor|anladı|sevindi|memnun|görüşmek üzere|hoşça kal|yardımcı (ol|edebil)|yönlendirebil|bakabil|netleştir|ihtiyacım|yazabilirsiniz|buradayı|hello|hi|thank|thanks|welcome|sorry|apologi[sz]e|understand|glad|happy to help|help you|goodbye|have a (nice|good|great))`)
	// statement matches what can carry a fact inside a question or courtesy:
	// an amount or a period, or a finished clause in front of a comma ("it
	// takes a week, what is your order number?").
	statement = regexp.MustCompile(`[%₺$€]|[0-9]+\s*(gün|saat|dakika|hafta|ay|yıl|tl|lira|euro|dolar|day|hour|minute|week|month|year)` +
		`|(\p{L}(yor|yoruz|yorum|yorsunuz|[ae]ca[kğ]\p{L}*|[ae]ce[kğ]\p{L}*|[ae]bilir|ılır|ilir|ulur|ülür|nır|nir|nur|nür|m[ae]z|d[ıiuü]r|t[ıiuü]r)|[^\p{L}](gelir|gider|olur|sürer|gerekir|çıkar|var|yok))(,|;|:)\s`)
	openingCourtesy = regexp.MustCompile(`^(anlıyorum|anlıyoruz|rica ederim|rica ederiz|teşekkür ederim|teşekkür ederiz|teşekkürler|merhaba|üzgünüm|üzgünüz),\s*`)
)

// chatOnly reports whether a text only asks the customer something or is
// polite: every sentence is a question or a courtesy, and none of them
// states a fact, claims an action or links somewhere.
func chatOnly(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxChatMessage || !safeUnsourced(text) {
		return false
	}
	ok := true
	check := func(sentence string) {
		sentence = strings.ToLower(strings.TrimSpace(sentence))
		if sentence == "" {
			return
		}
		rest := openingCourtesy.ReplaceAllString(sentence, "")
		if rest == "" {
			return
		}
		question := strings.HasSuffix(sentence, "?")
		if statement.MatchString(rest) || !question && (!courtesy.MatchString(rest) || statesMore.MatchString(rest)) {
			ok = false
		}
	}
	last := 0
	for _, m := range anySentenceEnd.FindAllStringIndex(text, -1) {
		check(text[last:m[1]])
		last = m[1]
	}
	check(text[last:])
	return ok
}

// asksQuestion reports whether a chat reply waits for the customer.
func asksQuestion(text string) bool { return strings.Contains(text, "?") }

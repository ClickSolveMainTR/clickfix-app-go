package usecase

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
)

// CF-251: the customer reply is latency bound (first meaningful answer p50
// under 5 s, p90 under 10 s). This file holds what keeps it there: the reply
// no longer waits for triage unless it reads it, one model call answers from
// context prepared up front, generation has a deadline, and every reply logs
// its end-to-end time.

// DefaultReplyTimeout bounds one customer reply generation. Past it the
// customer gets the handoff notice instead of waiting for a slow provider.
const DefaultReplyTimeout = 20 * time.Second

func (s *Service) replyTimeout() time.Duration {
	if s.ReplyTimeout > 0 {
		return s.ReplyTimeout
	}
	return DefaultReplyTimeout
}

// replyNeedsTriage reports whether the reply reads the triage of the same
// message: a category allowlist, a published procedure or a connected
// system playbook (both matched by the triage intent). Only then triage
// stays in front of the reply; otherwise the customer is answered first and
// triage, which serves the agents, runs after it. An unknown answer keeps
// the safe order.
func (s *Service) replyNeedsTriage(ctx context.Context, org int64, cfg model.Config) bool {
	if len(cfg.Categories) > 0 {
		return true
	}
	const page = 200
	procedures, err := s.Repo.Q.AIProcedures(ctx, db.AIProceduresParams{OrganizationID: org, Limit: page})
	if err != nil || len(procedures) == page {
		// Unknown, or more procedures than one page shows: keep triage first.
		return true
	}
	for _, p := range procedures {
		if len(p.Published) > 0 && string(p.Published) != "null" {
			return true
		}
	}
	if s.Systems != nil {
		intents, err := s.Systems.Intents(ctx, org)
		if err != nil || len(intents) > 0 {
			return true
		}
	}
	return false
}

// replyTools are the tools an autonomous reply may call. What the model used
// to fetch with a tool turn of about two seconds each is in its context
// already: the transcript (conversation_history), the retrieved public
// knowledge (knowledge_search) and the customer's fields (lookup_contact).
// Approval-only tools cannot run without a person and are left out. That
// leaves the organization's own HTTP tools.
func (s *ToolService) replyTools(ctx context.Context, org int64) ([]ai.Tool, error) {
	offered, err := s.Offered(ctx, org)
	if err != nil {
		return nil, err
	}
	prepared := map[string]bool{"lookup_contact": true, "conversation_history": true, "knowledge_search": true}
	out := make([]ai.Tool, 0, len(offered))
	for _, tool := range offered {
		if tool.RequiresApproval || prepared[tool.Name] {
			continue
		}
		out = append(out, tool)
	}
	return out, nil
}

// piiPlaceholder starts a masked value. A text that still carries one is
// never sent to a customer.
const piiPlaceholder = "[PII_"

// maskedName is a masked name with its form of address.
const maskedName = `(?:(?:sayın|sn\.|dear|mr\.?|mrs\.?|ms\.?)[ \t]+)*\[PII_NAME_[a-z]+_[0-9]+\](?:[ \t]+(?:bey|hanım|hn\.))?[ \t]*`

// A masked name only addresses the customer when it opens a sentence and a
// comma or exclamation mark closes it ("X Bey, ..."), or when it follows a
// greeting or thanks ("Merhaba X Bey, ..."). The word before a sentence end
// has four letters or more, so "Dr. X, ..." is not one.
var (
	openingName = regexp.MustCompile(`(?i)(^|\n[ \t]*|\p{L}{4,}[.!?]\s+)` + maskedName + `[,!][ \t]*`)
	// titledName is a masked name that is a sentence of its own ("X Bey.").
	titledName   = regexp.MustCompile(`(?i)^\[PII_NAME_[a-z]+_[0-9]+\][ \t]+(?:bey|hanım|hn)\.[ \t]+`)
	greetingName = regexp.MustCompile(`(?i)((?:^|[^\p{L}])(?:merhaba(?:lar)?|selam(?:lar)?|günaydın|iyi (?:günler|akşamlar|çalışmalar)|teşekkürler|teşekkür eder(?:im|iz)|rica eder(?:im|iz)|anlıyor(?:um|uz)|haklısınız|geçmiş olsun|hello|hi|thanks|thank you)),?[ \t]+` + maskedName + `([,.!]|$)`)
)

// dropMaskedSalutation removes the masked name the model addressed the
// customer with (CF-257). "Kemal Bey, ..." comes back masked by the output
// guard, which used to cost the customer the whole answer. A masked value
// anywhere else stays and still blocks the send.
func dropMaskedSalutation(text, locale string) string {
	if !strings.Contains(text, piiPlaceholder+"NAME_") {
		return text
	}
	text = titledName.ReplaceAllString(strings.TrimSpace(text), "")
	text = greetingName.ReplaceAllString(text, "${1}${2}")
	var out strings.Builder
	last := 0
	for _, m := range openingName.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(text[last:m[3]])
		rest := text[m[1]:]
		capital := capitalized(rest, locale)
		out.WriteString(capital)
		last = len(text) - len(rest)
		if capital != "" {
			_, size := utf8.DecodeRuneInString(rest)
			last += size
		}
	}
	out.WriteString(text[last:])
	return strings.TrimSpace(out.String())
}

// capitalized returns the upper-case first letter of a sentence that lost its
// opening name, or "" when it stays as written (a link, "iPhone").
func capitalized(sentence, locale string) string {
	word, _, _ := strings.Cut(sentence, " ")
	r, size := utf8.DecodeRuneInString(word)
	if size == 0 || !unicode.IsLower(r) || strings.Contains(word, "://") || strings.ContainsFunc(word[size:], unicode.IsUpper) {
		return ""
	}
	if r == 'i' && strings.HasPrefix(locale, "tr") {
		return "İ"
	}
	return string(unicode.ToUpper(r))
}

// The model's handoff message to the customer has these bounds.
const (
	minHandoffMessage = 15
	maxHandoffMessage = 1200
)

var handoffLink = regexp.MustCompile(`(?i)(https?://|www\.)`)

// actionClaim matches a first-person or passive claim that something was
// done, is being done or will be done for the customer (refund, cancel,
// update, create, send ...), in Turkish and English. The handoff message is
// not grounded in sources, so such a claim sends the generic notice instead.
// It errs on the side of the notice: a question like "ödeme yapıldı mı?"
// matches too.
var actionClaim = regexp.MustCompile(`(^|[^\p{L}])(` +
	`(iade|iptal|teslim|tahsil|kayıt|rezerve|aktive|onay|talep|transfer|havale)\s+(ettim|ettik|edildi|edilmiştir|ediyorum|ediyoruz|edeceğim|edeceğiz|edilecek|edilecektir)` +
	`|güncelledi[mk]|güncellendi|oluşturdu[mk]|oluşturuldu|gönderdi[mk]|gönderildi|tamamladı[mk]|tamamlandı|onayladı[mk]|onaylandı` +
	`|başlattı[mk]|başlatıldı|değiştirdi[mk]|değiştirildi|sıfırladı[mk]|sıfırlandı|tanımladı[mk]|tanımlandı|düzeltti[mk]|düzeltildi` +
	`|çözdü[mk]|çözüldü|kaldırdı[mk]|kaldırıldı|ekledi[mk]|eklendi|yaptı[mk]|yapıldı|yapılmıştır|açtı[mk]|kapattı[mk]` +
	`|yapacağım|yapacağız|göndereceğim|göndereceğiz|arayacağım|arayacağız|güncelleyeceğim|güncelleyeceğiz` +
	`|(i|we)(\s+have|'ve|\s+had|\s+just)?\s+(already\s+)?(refunded|cancell?ed|updated|changed|created|opened|issued|processed|sent|reset|approved|completed|fixed|resolved|removed|added|activated|booked|scheduled)` +
	`|(has|have|had)\s+been\s+(refunded|cancell?ed|updated|changed|created|opened|issued|processed|sent|reset|approved|completed|fixed|resolved|removed|added|activated|booked|scheduled|shipped)` +
	`|(i|we)('ll|\s+will)\s+(refund|cancel|update|change|create|open|issue|process|send|reset|approve|complete|fix|resolve|remove|add|activate|book|schedule|call)` +
	`)($|[^\p{L}])`)

// quotedWords matches a short quotation (up to three words): the customer's
// own words or a status on their screen ("tamamlandı"), not a claim of ours
// (CF-256). A longer quotation is still checked.
var quotedWords = regexp.MustCompile(`["“”]\s*[\p{L}\p{N}]+(\s+[\p{L}\p{N}]+){0,2}\s*["“”]`)

// noteClaim matches "I added your note (to the request)" (CF-258). What the
// customer wrote is in the conversation the team reads, so it is true and
// promises nothing. Without a target it must open the sentence: a note added
// to an order is an action (CF-260).
var noteClaim = regexp.MustCompile(`(^|[^\p{L}])(not\s+olarak|(notunuzu|notlarınızı|mesajınızı|açıklamanızı|bu\s+bilgiyi|bu\s+bilgileri|bilgilerinizi)\s+(talebe|talebinize|konuşmaya|nota|notlara))\s+ekledi[mk]($|[^\p{L}])|(^|[.!?]\s+|\n\s*)(notunuzu|notlarınızı)\s+ekledi[mk]($|[^\p{L}])`)

func claimsAction(text string) bool {
	text = quotedWords.ReplaceAllString(strings.ToLower(text), " ")
	return actionClaim.MatchString(noteClaim.ReplaceAllString(text, " "))
}

var (
	// sentenceEnd ends a sentence; a short word before the period ("Sn.",
	// "vb.") or a number ("3.") does not.
	sentenceEnd = regexp.MustCompile(`\p{L}{4,}["”)]?[.!?…]+\s+|\n+`)
	// cannotSay matches "I cannot give a time": it states nothing about the
	// request.
	cannotSay = regexp.MustCompile(`(^|[^\p{L}])(\p{L}*(veremiyor|söyleyemiyor|bilemiyor|paylaşamıyor)(um|uz)|(i|we)\s+(can't|cannot)\s+(say|give|tell|confirm))($|[^\p{L}])`)
	// secondClause: a number or another clause in the sentence can still
	// carry the outcome ("it takes 3 days, could you share ...?").
	secondClause = regexp.MustCompile(`[0-9,;:–—]|\s(ama|ancak|fakat|ve|but|and)\s`)
)

// dropActionClaims removes the sentences that claim an action, so that one of
// them no longer costs the customer the whole handoff message (CF-258). What
// follows a claim may describe its outcome ("it arrives in 3 days"): from
// there on only plain questions and "I cannot say" stay.
func dropActionClaims(text string) string {
	if !claimsAction(text) {
		return text
	}
	var out strings.Builder
	claimed := false
	keep := func(sentence string) {
		if claimsAction(sentence) {
			claimed = true
			return
		}
		if claimed && (secondClause.MatchString(strings.ToLower(sentence)) ||
			!strings.HasSuffix(strings.TrimSpace(sentence), "?") && !cannotSay.MatchString(strings.ToLower(sentence))) {
			return
		}
		out.WriteString(sentence)
	}
	last := 0
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		keep(text[last:m[1]])
		last = m[1]
	}
	keep(text[last:])
	return strings.TrimSpace(out.String())
}

var (
	anySentenceEnd = regexp.MustCompile(`[.!?…]+\s+|\n+`)
	// missingKnowledge matches a sentence that ends in "there is no
	// information" or "I cannot say", or opens with it in English.
	missingKnowledge = regexp.MustCompile(`(^|[^\p{L}])(bilgi(m|miz)?\s+(yok|bulunmuyor|yer\s+almıyor)` +
		`|(veremiyor|söyleyemiyor|bilemiyor|paylaşamıyor|yazamıyor|doğrulayamıyor|yanıtlayamıyor|cevaplayamıyor)(um|uz))[.!…\s]*$` +
		`|^(i|we)\s+(don't|do\s+not)\s+have\s+(any\s+|the\s+|this\s+|that\s+|enough\s+)?information[^,]*$` +
		`|^(i|we)\s+(can't|cannot)\s+(say|tell|confirm)[^,]*$`)
	// statesMore matches what can carry a fact next to it: a number, a
	// contrast or reason, or a clause with its own verb ("it ships
	// tomorrow, but I cannot say when"). It errs on the side of dropping.
	statesMore = regexp.MustCompile(`[0-9%;:–—]|(^|[^\p{L}])(ama|ancak|fakat|çünkü|but|because|and|so)($|[^\p{L}])` +
		`|\p{L}(d[ıiuü]r|t[ıiuü]r|yor|yoruz|yorum|[ae]ca[kğ]|[ae]ce[kğ]|[aeıiuü]r|m[ae]z|d[ıiuü]|t[ıiuü]|m[ıiuü]ş)(,|\s+ve\s)|(^|[^\p{L}])(var|yok)(,|\s+ve\s)`)
)

var (
	// notFound matches "I could not find it in the information" (CF-265).
	// It needs the word information or source: "I could not find your
	// order" would be a claim about records the agent never read.
	notFound = regexp.MustCompile(`(^|[^\p{L}])(bilgi|kaynak)\p{L}*\s+(\p{L}+\s+)?bulamadı(m|k)[.!…\s]*$` +
		`|^(i|we)\s+(couldn't|could\s+not)\s+find\s+(it|this|that)\s+in\s+(my|our|the)\s+(information|sources)[.!…\s]*$`)
	// missingClause ends the part of a sentence that says the information is
	// missing where the model goes on with what the team will do or why
	// ("…bilgi yok; ekibimiz netleştirecek", "…bilgi yok, bu yüzden …"). Only
	// the part in front of it may stay (CF-265).
	missingClause = regexp.MustCompile(`\s*;\s*|,\s+(bu\s+(yüzden|nedenle|sebeple)|ancak|ama|fakat|so|but)\s`)
)

// onlyMissingKnowledge keeps the sentences of an unsourced answer that only
// say the information is missing (CF-261). Everything else in it may be an
// invented fact and goes; so does what follows the missing information in
// the same sentence (CF-265).
func onlyMissingKnowledge(text string) string {
	var kept []string
	last := 0
	keep := func(sentence string) {
		sentence = strings.TrimSpace(sentence)
		if loc := missingClause.FindStringIndex(sentence); loc != nil {
			sentence = strings.TrimSpace(sentence[:loc[0]]) + "."
		}
		lower := strings.ToLower(sentence)
		if (missingKnowledge.MatchString(lower) || notFound.MatchString(lower)) && !statesMore.MatchString(lower) {
			kept = append(kept, sentence)
		}
	}
	for _, m := range anySentenceEnd.FindAllStringIndex(text, -1) {
		keep(text[last:m[1]])
		last = m[1]
	}
	keep(text[last:])
	return strings.Join(kept, " ")
}

// safeHandoffMessage decides whether the model's own handoff message may go
// to the customer in place of the generic notice (CF-251). It holds no fact
// the application can check against a source, so it must be short, carry no
// masked value, pass the output guard, link nowhere and claim no action.
// The reply instructions ask for exactly that; this is the backstop.
func safeHandoffMessage(text string) bool {
	text = strings.TrimSpace(text)
	if n := utf8.RuneCountInString(text); n < minHandoffMessage || n > maxHandoffMessage {
		return false
	}
	return safeUnsourced(text)
}

// safeUnsourced is the checkable part of "this text needs no source": no
// masked value, accepted by the output guard, no link and no claimed action.
func safeUnsourced(text string) bool {
	if strings.Contains(text, piiPlaceholder) || ai.Guard(text) != nil || handoffLink.MatchString(text) {
		return false
	}
	return !claimsAction(text)
}

// replyTrace times one customer reply from the stored inbound message to
// the posted answer (or handoff notice).
type replyTrace struct {
	// received is when the customer's message was stored.
	received time.Time
	// started is when this consumer began handling it.
	started time.Time
	// triageFirst: triage ran in front of the reply (the reply reads it).
	triageFirst bool
	triage      time.Duration
	// prepare is the handler work in front of the model call (minus
	// triage), model the generation, deliver the post of the answer.
	modelStarted time.Time
	model        time.Duration
	// replied is when the customer-facing message was posted.
	replied time.Time
	tools   int
	memory  string
}

func newReplyTrace(msg db.Message) *replyTrace {
	t := &replyTrace{started: time.Now(), received: msg.CreatedAt.Time}
	if !msg.CreatedAt.Valid {
		t.received = t.started
	}
	return t
}

func ms(d time.Duration) int64 { return max(d, 0).Milliseconds() }

// log writes the structured end-to-end measurement of one reply job:
// message received -> handler started (outbox + queue) -> model call ->
// customer message posted. received_to_reply_ms is the number the product
// promises; it is 0 when nothing was posted to the customer.
func (t *replyTrace) log(ctx context.Context, org int64, conv db.Conversation, msg db.Message, run uuid.UUID, status, outcome string) {
	if t == nil {
		return
	}
	now := time.Now()
	queueWait := int64(0)
	if d, ok := eventdispatch.DeliveryOf(ctx); ok && !d.EnqueuedAt.IsZero() {
		queueWait = ms(d.StartedAt.Sub(d.EnqueuedAt))
	}
	prepare, toReply := int64(0), int64(0)
	if !t.modelStarted.IsZero() {
		prepare = ms(t.modelStarted.Sub(t.started) - t.triage)
	}
	if !t.replied.IsZero() {
		toReply = ms(t.replied.Sub(t.received))
	}
	slog.InfoContext(ctx, "ai_reply_latency",
		"organization_id", org, "conversation_id", conv.ID, "message_uuid", msg.Uuid, "run_uuid", run,
		"channel", conv.ChannelType, "status", status, "outcome", outcome,
		"received_to_start_ms", ms(t.started.Sub(t.received)), "queue_wait_ms", queueWait,
		"triage_first", t.triageFirst, "triage_ms", ms(t.triage), "prepare_ms", prepare,
		"model_ms", ms(t.model), "handler_ms", ms(now.Sub(t.started)),
		"received_to_reply_ms", toReply, "tools", t.tools, "memory", t.memory)
}

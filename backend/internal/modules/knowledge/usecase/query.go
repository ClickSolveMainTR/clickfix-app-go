package usecase

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// lexicalWords is how many words of a query Meilisearch reads; the rest
	// is ignored.
	lexicalWords = 10
	// maxQuery bounds the search text in bytes (SearchScoped takes 4000).
	maxQuery = 4000
)

// foldWord writes a word in small letters without Turkish and Western accents.
var foldWord = strings.NewReplacer("ı", "i", "İ", "i", "I", "i", "ş", "s", "Ş", "s", "ğ", "g", "Ğ", "g", "ü", "u", "Ü", "u", "ö", "o", "Ö", "o",
	"ç", "c", "Ç", "c", "â", "a", "Â", "a", "î", "i", "Î", "i", "û", "u", "Û", "u",
	"\u0307", "", "\u0306", "", "\u0308", "", "\u0327", "", "\u0301", "", "\u0300", "", "\u0302", "", "\u0303", "")

// commonWords carry no subject: a search leaves them out. Folded.
var commonWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("ve veya ya da de bir bu su o icin ile mi mu ne nasil var yok ben biz siz " +
		"the a an is are do does you your i my it to of in on for and or can we what how with me there at be if when " +
		// Asides and question words of a chat.
		"peki tamam evet hayir merhaba selam selamlar iyi gunler aksamlar gunaydin tesekkurler tesekkur ederim ederiz sagolun rica lutfen acaba " +
		"musunuz misiniz miyim muyum miyiz muyuz misin musun ki ama fakat bana size bende sizde kac kadar zaman hangi neden niye sey bunu bunun sunu onu onun simdi " +
		"hi hello thanks thank please ok okay yes no much many long would could should will") {
		m[w] = true
	}
	return m
}()

// maskToken is a masker placeholder ([PII_EMAIL_..._0]): no document has it.
var maskToken = regexp.MustCompile(`\[PII_[^\]]*\]`)

// searchWords are the different words of text that carry a subject, as they
// are written and in their order.
func searchWords(text string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, w := range strings.FieldsFunc(maskToken.ReplaceAllString(text, " "), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	}) {
		folded := strings.ToLower(foldWord.Replace(w))
		if commonWords[folded] || utf8.RuneCountInString(folded) < 2 || seen[folded] {
			continue
		}
		seen[folded] = true
		out = append(out, w)
	}
	return out
}

// lexicalQuery is the query of the word search: at most the words
// Meilisearch reads, without the common ones. CustomerQuery puts the last
// question first, so its words stay. A query of common words only is kept.
func lexicalQuery(query string) string {
	words := searchWords(query)
	if len(words) == 0 {
		words = strings.Fields(query)
	}
	return strings.Join(words[:min(len(words), lexicalWords)], " ")
}

// CustomerQuery is the search text of a reply (MCF-10): the customer's last
// message, and below it the one before that has a subject. A customer who goes
// on with a subject seldom names it again, however long the message is ("I
// typed it without a space but it gives the same error"); the last message
// alone lost it, and the reply became a handoff. messages are the customer's
// own, oldest first; what the AI or an agent wrote is never searched for.
func CustomerQuery(messages []string) string {
	own := []string{}
	for _, m := range messages {
		if m = strings.TrimSpace(m); m != "" {
			own = append(own, m)
		}
	}
	if len(own) == 0 {
		return ""
	}
	slices.Reverse(own)
	query := own[0]
	for _, before := range own[1:] {
		if len(searchWords(before)) > 0 { // not "Tamam, teşekkürler"
			query += "\n" + before
			break
		}
	}
	for len(query) > maxQuery {
		_, size := utf8.DecodeLastRuneInString(query)
		query = query[:len(query)-size]
	}
	return query
}

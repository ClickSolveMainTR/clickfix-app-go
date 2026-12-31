package usecase

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
)

// MCF-6: when a customer's words ask for a person.

// personKeyword is the default keyword that is also an everyday word
// ("insanlar bu ürünü seviyor mu"): it counts only in the phrases below.
const personKeyword = "insan"

// personPhrase matches a request for a person on folded text.
var personPhrase = regexp.MustCompile(`\b(` + strings.Join([]string{
	`(gercek|canli) (bir )?insan`,
	`bir insan(a|i|la)?\b`,
	`insan(la| ile) (\w+ ){0,2}(gorus|konus|yazis|iletisim)`,
	`insan(a|i)? (\w+ )?(bagla|aktar|yonlendir)`,
	`insan (istiyor|istiyom|isterim|lazim|yok mu|var mi|temsilci|destek)`,
}, "|") + `)|^\W*insan( lutfen)?\W*$`)

// foldText lowercases with Turkish rules (İ, I and ı are one letter) and
// drops diacritics, also the dot an "İ" leaves behind when it arrives as two
// code points.
func foldText(s string) string {
	return strings.ReplaceAll(capability.Fold(s), "\u0307", "")
}

// asksForPerson reports whether text holds one of the organization's handoff
// keywords. A keyword matches from the start of a word, so its suffixed forms
// count ("temsilciye") and the inside of another word does not.
func asksForPerson(keywords []string, text string) bool {
	folded := foldText(text)
	return slices.ContainsFunc(keywords, func(keyword string) bool {
		keyword = strings.TrimSpace(foldText(keyword))
		if keyword == personKeyword {
			return personPhrase.MatchString(folded)
		}
		return keyword != "" && startsWord(folded, keyword)
	})
}

// startsWord reports whether stem occurs in text at the start of a word.
func startsWord(text, stem string) bool {
	for from := 0; ; {
		at := strings.Index(text[from:], stem)
		if at < 0 {
			return false
		}
		at += from
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		if at == 0 || !unicode.IsLetter(before) && !unicode.IsDigit(before) {
			return true
		}
		from = at + len(stem)
	}
}

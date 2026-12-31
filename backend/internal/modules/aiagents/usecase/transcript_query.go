package usecase

import (
	"regexp"
	"strings"

	kb "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/usecase"
)

// transcriptLine starts a message in a saved transcript: the sender types of
// context() and the labels people write in a simulation.
var transcriptLine = regexp.MustCompile(`(?i)^(contact|customer|müşteri|agent|temsilci|bot|ai|system): ?(.*)$`)

// transcriptQuery is the knowledge search text of a transcript, so that a
// simulation searches as the live reply does (MCF-10). "" when it names no
// customer message.
func transcriptQuery(transcript string) string {
	own := []string{}
	customer := false
	for _, line := range strings.Split(transcript, "\n") {
		m := transcriptLine.FindStringSubmatch(line)
		switch {
		case m != nil:
			label := strings.ToLower(m[1])
			customer = label == "contact" || label == "customer" || label == "müşteri"
			if customer {
				own = append(own, m[2])
			}
		case customer:
			own[len(own)-1] += "\n" + line
		}
	}
	return kb.CustomerQuery(own)
}

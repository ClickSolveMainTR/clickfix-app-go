package usecase

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	kbmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
)

// sourceLabel is the short label of the i-th retrieved chunk.
func sourceLabel(i int) string { return fmt.Sprintf("s%d", i+1) }

// resolveSources replaces the source labels in the citation_ids of a
// structured answer with the chunks' UUIDs. A UUID stays as it is; a label
// that names no chunk becomes the nil UUID, which no citation matches. Text
// that is not such an answer is returned unchanged.
func resolveSources(text string, citations []kbmodel.Citation) string {
	var answer map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &answer) != nil {
		return text
	}
	var labels []string
	if raw, ok := answer["citation_ids"]; !ok || json.Unmarshal(raw, &labels) != nil || len(labels) == 0 {
		return text
	}
	ids := make([]string, 0, len(labels))
	for _, label := range labels {
		label = strings.Trim(strings.ToLower(strings.TrimSpace(label)), "[]")
		label = strings.TrimPrefix(label, "source=")
		id := uuid.Nil.String()
		if parsed, err := uuid.Parse(label); err == nil {
			id = parsed.String()
		}
		for i := range citations {
			if label == sourceLabel(i) {
				id = citations[i].ChunkUUID.String()
			}
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return text
	}
	answer["citation_ids"] = raw
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if enc.Encode(answer) != nil {
		return text
	}
	return strings.TrimSpace(out.String())
}

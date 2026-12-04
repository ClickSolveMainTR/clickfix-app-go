package usecase

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	kbmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
)

// CF-262: the model cites short labels; the run hands out chunk UUIDs.
func TestResolveSources(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	citations := []kbmodel.Citation{{ChunkUUID: first}, {ChunkUUID: second}}
	for name, tc := range map[string]struct {
		labels []string
		want   []uuid.UUID
	}{
		"labels":         {labels: []string{"s2", "S1"}, want: []uuid.UUID{second, first}},
		"written out":    {labels: []string{"source=s1", "[s1]"}, want: []uuid.UUID{first}},
		"a UUID stays":   {labels: []string{second.String()}, want: []uuid.UUID{second}},
		"unknown source": {labels: []string{"s1", "s9"}, want: []uuid.UUID{first, uuid.Nil}},
		"none":           {labels: []string{}, want: []uuid.UUID{}},
	} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"reply": "a <b> & c", "citation_ids": tc.labels})
			var got struct {
				Reply string      `json:"reply"`
				IDs   []uuid.UUID `json:"citation_ids"`
			}
			if err := json.Unmarshal([]byte(resolveSources(string(raw), citations)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Reply != "a <b> & c" || len(got.IDs) != len(tc.want) {
				t.Fatalf("got %+v", got)
			}
			for i := range tc.want {
				if got.IDs[i] != tc.want[i] {
					t.Fatalf("ids %v want %v", got.IDs, tc.want)
				}
			}
		})
	}
	for _, text := range []string{"plain text", `{"reply":"x"}`, `{"citation_ids":"s1"}`} {
		if got := resolveSources(text, citations); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}

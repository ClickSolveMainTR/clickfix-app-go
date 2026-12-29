package usecase

import (
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestSuccessor(t *testing.T) {
	t.Parallel()
	text := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
	statuses := []db.WorkConfigItem{
		{ID: 1, Name: "Yapılacak", Category: text("todo")},
		{ID: 2, Name: "Kodda", Category: text("in_progress")},
		{ID: 3, Name: "Testte", Category: text("in_progress")},
		{ID: 4, Name: "Bitti", Category: text("done")},
	}
	priorities := []db.WorkConfigItem{{ID: 5, Name: "Acil"}, {ID: 6, Name: "Normal", IsDefault: true}}
	labels := []db.WorkConfigItem{{ID: 7, Name: "Hata"}}
	id := uuid.New()
	chosen := []model.Replacement{{UUID: id, Name: " bitti "}}

	for _, tc := range []struct {
		name, kind, from, category string
		tasks                      int64
		items                      []db.WorkConfigItem
		replacements               []model.Replacement
		want                       int64
	}{
		{"same name and category", "status", "testte", "in_progress", 1, statuses, nil, 3},
		{"same name, other category", "status", "Bitti", "in_progress", 1, statuses, nil, 2},
		{"first of the category", "status", "Devam ediyor", "in_progress", 1, statuses, nil, 2},
		{"category is gone", "status", "İncelemede", "in_review", 1, statuses, nil, 0},
		{"chosen", "status", "İncelemede", "in_review", 1, statuses, chosen, 4},
		{"chosen goes before the match", "status", "Testte", "in_progress", 1, statuses, chosen, 4},
		{"unknown choice", "status", "İncelemede", "in_review", 1, statuses, []model.Replacement{{UUID: id, Name: "Yok"}}, 0},
		{"deleted tasks only", "status", "İncelemede", "in_review", 0, statuses, nil, 1},
		{"deleted tasks keep the category", "status", "Devam ediyor", "in_progress", 0, statuses, nil, 2},
		{"priority by name", "priority", "acil", "", 1, priorities, nil, 5},
		{"priority default", "priority", "Yüksek", "", 1, priorities, nil, 6},
		{"label by name", "label", "HATA", "", 1, labels, nil, 7},
		{"label is gone", "label", "Tasarım", "", 1, labels, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := successor(tc.kind, db.WorkTaskItemsLeftRow{Uuid: id, Name: tc.from, Category: text(tc.category), Tasks: tc.tasks}, tc.items, tc.replacements)
			if got != tc.want || ok != (tc.want != 0) {
				t.Fatalf("successor = %d, %v, want %d", got, ok, tc.want)
			}
		})
	}
}

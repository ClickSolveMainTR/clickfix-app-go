package demoseed

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

type demoConfigItem struct{ name, color, category string }

// demoLabels belong to the organization, so every project has them.
var demoLabels = []demoConfigItem{
	{"Hata", "#ef4444", ""},
	{"İyileştirme", "#3b82f6", ""},
	{"Tasarım", "#ec4899", ""},
	{"Müşteri isteği", "#f59e0b", ""},
}

// demoStatuses are the own statuses of the mobile app project; the other
// projects inherit the ones every organization starts with.
var demoStatuses = []demoConfigItem{
	{"Yapılacak", "#64748b", model.CategoryTodo},
	{"Devam ediyor", "#3b82f6", model.CategoryInProgress},
	{"Test ediliyor", "#8b5cf6", model.CategoryInReview},
	{"Mağaza onayında", "#f59e0b", model.CategoryInReview},
	{"Yayında", "#22c55e", model.CategoryDone},
	{"İptal", "#ef4444", model.CategoryCancelled},
}

// seedConfig adds the labels and statuses of the work management module (TMS-21).
func (s *seeder) seedConfig(ctx context.Context) error {
	if err := s.seedConfigSet(ctx, model.ConfigLabel, pgtype.Int8{}, demoLabels); err != nil {
		return err
	}
	if err := s.seedConfigSet(ctx, model.ConfigStatus, i8(s.projects["MU"].ID), demoStatuses); err != nil {
		return err
	}
	// AI may see our own text of projects that are not private (TMS-72).
	_, err := s.q.SaveWorkAISettings(ctx, db.SaveWorkAISettingsParams{OrganizationID: s.org.ID, Enabled: true, Providers: []string{ai.ProviderAnthropic}})
	return err
}

func (s *seeder) seedConfigSet(ctx context.Context, kind string, project pgtype.Int8, items []demoConfigItem) error {
	if err := s.q.AddWorkConfigSet(ctx, db.AddWorkConfigSetParams{OrganizationID: s.org.ID, Kind: kind, ProjectID: project}); err != nil {
		return err
	}
	set, err := s.q.LockWorkConfigSet(ctx, db.LockWorkConfigSetParams{OrganizationID: s.org.ID, Kind: kind, ProjectID: project})
	if err != nil {
		return err
	}
	for i, it := range items {
		if err := s.q.AddWorkConfigItem(ctx, db.AddWorkConfigItemParams{
			OrganizationID: s.org.ID, SetID: set.ID, Kind: kind, Name: it.name, Color: it.color,
			Category: pgtype.Text{String: it.category, Valid: it.category != ""}, SortOrder: int32(i), //nolint:gosec // a short list
		}); err != nil {
			return err
		}
	}
	return s.q.TouchWorkConfigSet(ctx, db.TouchWorkConfigSetParams{OrganizationID: s.org.ID, ID: set.ID})
}

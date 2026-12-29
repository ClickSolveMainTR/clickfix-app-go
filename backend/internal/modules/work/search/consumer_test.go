package search

import (
	"context"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
)

func TestMovesTasks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		changed []string
		want    bool
	}{
		{events.WorkProjectMemberSet, []string{"members"}, true},
		{events.WorkProjectMemberRemoved, []string{"members"}, true},
		{events.WorkProjectUpdated, []string{"description", "privacy"}, true},
		{events.WorkProjectUpdated, []string{"owner_department"}, true},
		{events.WorkProjectUpdated, []string{"name"}, true},
		{events.WorkProjectUpdated, []string{"key"}, true},
		{events.WorkProjectUpdated, []string{"description", "departments", "task_views"}, false},
		{events.WorkProjectCreated, nil, false},
	} {
		if got := movesTasks(c.name, c.changed); got != c.want {
			t.Errorf("%s %v = %v, want %v", c.name, c.changed, got, c.want)
		}
	}
}

// An event that names no record must not pass as done.
func TestEventWithoutRecord(t *testing.T) {
	t.Parallel()
	ev := events.Event{Name: events.WorkProjectUpdated, Version: 1, Payload: map[string]any{}}
	if err := New(nil, nil).handle(context.Background(), ev); err == nil {
		t.Error("no error")
	}
}

package departments_test

import (
	"context"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
	"github.com/google/uuid"
)

type slaCalls struct{ resyncs int }

func (*slaCalls) Sync(context.Context, int64, int64, time.Time) error { return nil }
func (s *slaCalls) Resync(int64)                                      { s.resyncs++ }

// TestDepartmentSLAReachesOpenConversations: another policy recomputes the
// open conversations (TMS-52), another description does not.
func TestDepartmentSLAReachesOpenConversations(t *testing.T) {
	f := setup(t)
	calls := &slaCalls{}
	f.svc.SLA = calls
	var policy uuid.UUID
	if err := f.pool.QueryRow(f.ctx, "INSERT INTO sla_policies (organization_id, name) VALUES ($1, 'Altın') RETURNING uuid", f.org.ID).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	text := "Yeni açıklama"
	chosen := deptscope.Optional{Set: true, Value: &policy}
	for i, step := range []struct {
		in   model.Input
		want int
	}{
		{model.Input{Description: &text}, 0},
		{model.Input{SLAPolicyUUID: chosen}, 1},
		{model.Input{SLAPolicyUUID: chosen}, 1},
		{model.Input{SLAPolicyUUID: deptscope.Optional{Set: true}}, 2},
	} {
		if _, err := f.svc.Update(f.ctx, f.org.ID, f.support.UUID, step.in); err != nil {
			t.Fatal(err)
		}
		if calls.resyncs != step.want {
			t.Errorf("step %d: resyncs = %d, want %d", i, calls.resyncs, step.want)
		}
	}
}

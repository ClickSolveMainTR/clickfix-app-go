package usecase

import (
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/jackc/pgx/v5/pgtype"
)

var alertStart = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// alertRows makes one record per minute offset; a pair is offset and weight.
func alertRows(first int64, pairs ...[2]int64) []db.WorkAlertEventsRow {
	out := make([]db.WorkAlertEventsRow, 0, len(pairs))
	for i, p := range pairs {
		out = append(out, db.WorkAlertEventsRow{
			Seq: first + int64(i), Weight: p[1], CreatedAt: pgtype.Timestamptz{Time: alertStart.Add(time.Duration(p[0]) * time.Minute), Valid: true},
		})
	}
	return out
}

func TestCountAlerts(t *testing.T) {
	rule := alertRule{threshold: 3, window: 10}
	at := func(minute int) time.Time { return alertStart.Add(time.Duration(minute) * time.Minute) }
	for name, tc := range map[string]struct {
		rows   []db.WorkAlertEventsRow
		last   *alertSpan
		open   bool
		grown  int64 // the count of last when it grew
		raised []alertSpan
	}{
		"one short of the threshold": {rows: alertRows(1, [2]int64{0, 1}, [2]int64{1, 1})},
		"the threshold":              {rows: alertRows(1, [2]int64{0, 1}, [2]int64{1, 1}, [2]int64{9, 1}), raised: []alertSpan{{1, 3, at(0), at(9), 3}}},
		"too slow":                   {rows: alertRows(1, [2]int64{0, 1}, [2]int64{1, 1}, [2]int64{10, 1}, [2]int64{15, 1})},
		"the window slides":          {rows: alertRows(1, [2]int64{0, 1}, [2]int64{8, 1}, [2]int64{12, 1}, [2]int64{13, 1}), raised: []alertSpan{{2, 4, at(8), at(13), 3}}},
		"one record that weighs enough": {
			rows: alertRows(1, [2]int64{0, 5}), raised: []alertSpan{{1, 1, at(0), at(0), 5}},
		},
		"more of the same is one alarm": {
			rows:   alertRows(1, [2]int64{0, 3}, [2]int64{1, 3}, [2]int64{500, 1}),
			raised: []alertSpan{{1, 3, at(0), at(500), 7}},
		},
		"a day later is another alarm": {
			rows:   alertRows(1, [2]int64{0, 3}, [2]int64{1440, 3}),
			raised: []alertSpan{{1, 1, at(0), at(0), 3}, {2, 2, at(1440), at(1440), 3}},
		},
		"an open alarm grows": {
			rows: alertRows(1, [2]int64{0, 3}, [2]int64{1, 1}), last: &alertSpan{lastSeq: 1, lastAt: at(0), count: 3}, open: true, grown: 4,
		},
		"an open alarm that is old does not": {
			rows: alertRows(2, [2]int64{1440, 1}), last: &alertSpan{lastSeq: 1, lastAt: at(0), count: 3}, open: true,
		},
		"a reviewed alarm keeps its records": {
			rows: alertRows(1, [2]int64{0, 3}, [2]int64{1, 2}), last: &alertSpan{lastSeq: 1, lastAt: at(0), count: 3},
		},
		"and the next ones make a new alarm": {
			rows: alertRows(1, [2]int64{0, 3}, [2]int64{1, 2}, [2]int64{2, 1}), last: &alertSpan{lastSeq: 1, lastAt: at(0), count: 3},
			raised: []alertSpan{{2, 3, at(1), at(2), 3}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			grown, raised := countAlerts(rule, tc.rows, tc.last, tc.open)
			if grown != (tc.grown > 0) || (grown && tc.last.count != tc.grown) {
				t.Errorf("grown = %v, last = %+v, want %d", grown, tc.last, tc.grown)
			}
			if len(raised) != len(tc.raised) {
				t.Fatalf("raised = %+v, want %+v", raised, tc.raised)
			}
			for i := range raised {
				if raised[i] != tc.raised[i] {
					t.Errorf("raised = %+v, want %+v", raised[i], tc.raised[i])
				}
			}
		})
	}
}

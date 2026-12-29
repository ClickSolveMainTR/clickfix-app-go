package usecase

import (
	"errors"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

func TestWindowAt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	for name, c := range map[string]struct {
		starts, expires *time.Time
		from, to        time.Duration
		code            string
	}{
		"defaults":               {nil, nil, 0, 7 * day, ""},
		"later start":            {at(day), nil, day, 8 * day, ""},
		"past start is now":      {at(-day), at(30 * day), 0, 30 * day, ""},
		"30 days from the start": {at(day), at(31 * day), day, 31 * day, ""},
		"too long":               {nil, at(30*day + time.Second), 0, 0, "too_long"},
		"already over":           {nil, at(-time.Second), 0, 0, "invalid"},
		"no length":              {at(day), at(day), 0, 0, "invalid"},
		"ends before it starts":  {at(2 * day), at(day), 0, 0, "invalid"},
	} {
		w, err := windowAt(now, model.Temporary{StartsAt: c.starts, ExpiresAt: c.expires})
		if c.code != "" {
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Code != c.code || ve.Field != "temporary.expires_at" {
				t.Errorf("%s: %v, want %s", name, err, c.code)
			}
			continue
		}
		if err != nil || !w.StartsAt.Equal(now.Add(c.from)) || !w.ExpiresAt.Equal(now.Add(c.to)) {
			t.Errorf("%s: %+v, %v", name, w, err)
		}
	}
}

package usecase

import (
	"testing"
	"time"
)

func TestQuarter(t *testing.T) {
	istanbul := time.FixedZone("+03", 3*3600)
	for _, c := range []struct {
		at         time.Time
		this, next string
	}{
		{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "2027-01-01", "2027-04-01"},
		{time.Date(2027, 3, 31, 23, 59, 59, 0, time.UTC), "2027-01-01", "2027-04-01"},
		{time.Date(2027, 5, 31, 12, 0, 0, 0, time.UTC), "2027-04-01", "2027-07-01"},
		{time.Date(2027, 9, 30, 0, 0, 0, 0, time.UTC), "2027-07-01", "2027-10-01"},
		{time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC), "2027-10-01", "2028-01-01"},
		{time.Date(2028, 1, 1, 2, 0, 0, 0, istanbul), "2027-10-01", "2028-01-01"},
	} {
		if this, next := quarter(c.at).Format(time.DateOnly), nextQuarter(c.at).Format(time.DateOnly); this != c.this || next != c.next {
			t.Errorf("%s: %s, %s; want %s, %s", c.at, this, next, c.this, c.next)
		}
	}
}

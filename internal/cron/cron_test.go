package cron_test

import (
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/cron"
)

const (
	friday = "2026-02-13 09:00"
	sunday = "2026-02-15 09:00"
)

func TestHas(t *testing.T) {
	t.Parallel()

	tests := []struct {
		written, at string
		want        bool
	}{
		{"0 9 * * *", friday, true},
		{"0 9 * * *", "2026-02-13 09:01", false},
		{"*/15 * * * *", "2026-02-13 09:45", true},
		{"*/15 * * * *", "2026-02-13 09:50", false},
		{"5/20 * * * *", "2026-02-13 09:45", true},
		{"5/20 * * * *", friday, false},
		{"0 9,18-20 * * *", "2026-02-13 19:00", true},
		{"0 9 * * 1-5", friday, true},
		{"0 9 * * 1-5", sunday, false},
		{"0 9 * * 7", sunday, true},
		{"0 9 * * 5-7", sunday, true},
		{"0 9 * 3 *", friday, false},
		{"0 9 15 * 5", friday, true},
		{"0 9 15 * *", friday, false},
		{"0 9 */2 * 5", sunday, false},
	}

	for _, test := range tests {
		t.Run(test.written+" at "+test.at, func(t *testing.T) {
			t.Parallel()

			schedule, err := cron.Parse(test.written)
			if err != nil {
				t.Fatal(err)
			}

			if got := schedule.Has(clock(t, test.at)); got != test.want {
				t.Errorf("got %t", got)
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	t.Parallel()

	for _, written := range []string{
		"", "0 9 * *", "0 9 * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8",
		"5-1 * * * *", "*/0 * * * *", "*/x * * * *", "-5 * * * *", "1- * * * *", "a * * * *", ", * * * *", "@daily",
	} {
		_, err := cron.Parse(written)
		if err == nil {
			t.Errorf("%q is a schedule", written)
		}
	}
}

func TestBetweenFindsAMinuteThatALateLookPassed(t *testing.T) {
	t.Parallel()

	schedule, err := cron.Parse("0 9 * * *")
	if err != nil {
		t.Fatal(err)
	}

	nine := clock(t, friday)

	tests := []struct {
		name         string
		after, until time.Time
		want         bool
	}{
		{"before it", nine.Add(-time.Minute), nine.Add(-time.Second), false},
		{"at it", nine.Add(-time.Second), nine, true},
		{"past it", nine.Add(-time.Second), nine.Add(3 * time.Minute), true},
		{"after it was seen", nine, nine.Add(time.Minute), false},
	}

	for _, test := range tests {
		if got := schedule.Between(test.after, test.until); got != test.want {
			t.Errorf("%s: got %t", test.name, got)
		}
	}
}

func clock(t *testing.T, written string) time.Time {
	t.Helper()

	lima, err := time.LoadLocation("America/Lima")
	if err != nil {
		t.Fatal(err)
	}

	at, err := time.ParseInLocation("2006-01-02 15:04", written, lima)
	if err != nil {
		t.Fatal(err)
	}

	return at
}

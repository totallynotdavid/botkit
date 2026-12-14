package events

import (
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	dayLayout   = "2006-01-02"
	daysPerWeek = 7
)

// parseStart reads a day and a time of day on the clocks of zone. A weekday is
// the next one whose time has not passed.
func parseStart(day, clock string, now time.Time, zone *time.Location) (time.Time, error) {
	hour, minute, err := posts.ParseTime(clock)
	if err != nil {
		return time.Time{}, err //nolint:wrapcheck // the user reads it.
	}

	local := now.In(zone)
	startOn := func(date time.Time, ahead int) time.Time {
		return time.Date(date.Year(), date.Month(), date.Day()+ahead, hour, minute, 0, 0, zone)
	}

	date, weekly, known := parseDay(day, local)
	if !known {
		return time.Time{}, messaging.Refuse(
			"I don't know the day %q. Use today, tomorrow, a weekday such as fri, or a date such as 2027-03-06.", day)
	}

	start := startOn(date, 0)
	if weekly && !start.After(now) {
		start = startOn(date, daysPerWeek)
	}

	if !start.After(now) {
		return time.Time{}, messaging.Refuse("That time has passed. It is %s now in %s.", local.Format(startLayout), zone)
	}

	return start, nil
}

// parseDay returns the date that a word names, and whether it comes back every
// week.
func parseDay(word string, today time.Time) (date time.Time, weekly, known bool) {
	word = strings.ToLower(word)

	switch word {
	case "today":
		return today, false, true
	case "tomorrow":
		return today.AddDate(0, 0, 1), false, true
	}

	weekday, found := posts.ParseWeekday(word)
	if found {
		ahead := int(weekday-today.Weekday()+daysPerWeek) % daysPerWeek

		return today.AddDate(0, 0, ahead), true, true
	}

	date, err := time.Parse(dayLayout, word)

	return date, false, err == nil
}

package posts

import (
	"fmt"
	"strings"
	"time"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	daily  = "daily"
	weekly = "weekly"

	clockLayout = "15:04"
	daysPerWeek = 7
)

// schedule is a time of day, every day or on one day of the week.
type schedule struct {
	daily   bool
	weekday time.Weekday
	hour    int
	minute  int
}

// parseSchedule reads "daily 09:00" or "weekly mon 09:00" from the start of text
// and returns what follows it.
func parseSchedule(text string) (plan schedule, rest string, err error) {
	kind, rest := module.CutWord(text)

	switch strings.ToLower(kind) {
	case daily:
		plan.daily = true
	case weekly:
		var day string

		day, rest = module.CutWord(rest)

		weekday, found := ParseWeekday(day)
		if !found {
			return schedule{}, "", messaging.Refuse("I don't know the day %q. Use mon, tue, wed, thu, fri, sat or sun.", day)
		}

		plan.weekday = weekday
	default:
		return schedule{}, "", messaging.Refuse("Say `daily` or `weekly` first, as in `daily 09:00` or `weekly mon 09:00`.")
	}

	clock, rest := module.CutWord(rest)

	plan.hour, plan.minute, err = ParseTime(clock)
	if err != nil {
		return schedule{}, "", err
	}

	return plan, rest, nil
}

// ParseTime reads a time of day such as 18:30.
func ParseTime(text string) (hour, minute int, err error) {
	at, err := time.Parse(clockLayout, text)
	if err != nil {
		return 0, 0, messaging.Refuse("I can't read the time %q. Use 24-hour time, as in 09:00 or 18:30.", text)
	}

	return at.Hour(), at.Minute(), nil
}

// ParseWeekday reads the name of a day, such as fri or friday.
func ParseWeekday(name string) (time.Weekday, bool) {
	name = strings.ToLower(name)

	for day := time.Sunday; day <= time.Saturday; day++ {
		full := strings.ToLower(day.String())
		if name == full || name == shortDay(day) {
			return day, true
		}
	}

	return 0, false
}

// weekdays are the names of the days, Monday first.
func weekdays() []string {
	names := make([]string, 0, time.Saturday+1)
	for day := time.Monday; day <= time.Saturday; day++ {
		names = append(names, shortDay(day))
	}

	return append(names, shortDay(time.Sunday))
}

func shortDay(day time.Weekday) string {
	const letters = 3

	return strings.ToLower(day.String()[:letters])
}

// String is the form parseSchedule reads. The store keeps it.
func (s schedule) String() string {
	clock := fmt.Sprintf("%02d:%02d", s.hour, s.minute)
	if s.daily {
		return daily + " " + clock
	}

	return weekly + " " + shortDay(s.weekday) + " " + clock
}

// next returns the first time after after, on the clocks of zone. A time that a
// clock change skips moves by that change.
func (s schedule) next(after time.Time, zone *time.Location) time.Time {
	local := after.In(zone)

	var candidate time.Time

	// A week later is the same weekday, for a time that has passed today.
	for ahead := range daysPerWeek + 1 {
		candidate = time.Date(local.Year(), local.Month(), local.Day()+ahead, s.hour, s.minute, 0, 0, zone)
		if candidate.After(after) && (s.daily || candidate.Weekday() == s.weekday) {
			break
		}
	}

	return candidate
}

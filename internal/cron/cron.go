// Package cron reads when something repeats, in the five fields that Unix has for
// it.
package cron

import (
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// Schedule is the minutes at which something happens. The zero Schedule has none.
type Schedule struct {
	minutes, hours, days, months, weekdays set
	// eitherDay is for a schedule that names days of the month and of the week. As in
	// Unix, a day that is one of either is enough.
	eitherDay bool
}

// set has a bit for each number in it.
type set uint64

func (s set) has(number int) bool { return s&(1<<number) != 0 }

// field is one of the five, with the numbers that it takes.
type field struct {
	name     string
	from, to int
}

const sunday = 7

// Parse reads the minute, the hour, the day of the month, the month and the day of
// the week. Each is "*", a number, a range such as "1-5", a list of them with
// commas, or any of these in steps, such as "*/15". Sunday is 0 or 7. The error is
// a *messaging.RefusalError.
func Parse(written string) (Schedule, error) {
	fields := []field{{"minute", 0, 59}, {"hour", 0, 23}, {"day", 1, 31}, {"month", 1, 12}, {"weekday", 0, sunday}}

	parts := strings.Fields(written)
	if len(parts) != len(fields) {
		return Schedule{}, messaging.Refuse(
			"Write five fields: minute, hour, day, month and weekday. 0 9 * * 1-5 is 9:00 from Monday to Friday.")
	}

	sets := make([]set, 0, len(fields))

	for index, one := range fields {
		read, err := one.parse(parts[index])
		if err != nil {
			return Schedule{}, err
		}

		sets = append(sets, read)
	}

	parsed := Schedule{minutes: sets[0], hours: sets[1], days: sets[2], months: sets[3], weekdays: sets[4]}
	parsed.eitherDay = !strings.HasPrefix(parts[2], "*") && !strings.HasPrefix(parts[4], "*")

	if parsed.weekdays.has(sunday) {
		parsed.weekdays |= 1 << time.Sunday
	}

	return parsed, nil
}

func (f field) parse(written string) (set, error) {
	var all set

	for part := range strings.SplitSeq(written, ",") {
		from, to, step, isRead := f.span(part)
		if !isRead || from < f.from || to > f.to || from > to || step < 1 {
			return 0, messaging.Refuse("The %s cannot be %q. It goes from %d to %d.", f.name, part, f.from, f.to)
		}

		for number := from; number <= to; number += step {
			all |= 1 << number
		}
	}

	return all, nil
}

// span reads one part of a list.
func (f field) span(part string) (from, to, step int, isRead bool) {
	numbers, every, hasStep := strings.Cut(part, "/")
	step = 1

	if hasStep {
		step, isRead = number(every)
		if !isRead {
			return 0, 0, 0, false
		}
	}

	if numbers == "*" {
		return f.from, f.to, step, true
	}

	first, last, isRange := strings.Cut(numbers, "-")
	from, isRead = number(first)

	switch {
	case !isRead:
		return 0, 0, 0, false
	case isRange:
		to, isRead = number(last)
	case hasStep:
		// "5/10" goes on from 5 to the end.
		to = f.to
	default:
		to = from
	}

	return from, to, step, isRead
}

// number reads digits alone, without a sign.
func number(written string) (int, bool) {
	const small = 8

	read, err := strconv.ParseUint(written, 10, small)

	return int(read), err == nil
}

// Has reports whether the minute of at is in the schedule, on the clock of its
// location.
func (s Schedule) Has(at time.Time) bool {
	return s.minutes.has(at.Minute()) && s.hours.has(at.Hour()) && s.months.has(int(at.Month())) && s.hasDay(at)
}

// Between reports whether a minute of the schedule began after the one and not after
// the other, on the clock of until.
func (s Schedule) Between(after, until time.Time) bool {
	for at := until.Truncate(time.Minute); at.After(after); at = at.Add(-time.Minute) {
		if s.Has(at) {
			return true
		}
	}

	return false
}

func (s Schedule) hasDay(at time.Time) bool {
	isDay, isWeekday := s.days.has(at.Day()), s.weekdays.has(int(at.Weekday()))
	if s.eitherDay {
		return isDay || isWeekday
	}

	return isDay && isWeekday
}

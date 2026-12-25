package azumi

import (
	"fmt"
	"slices"
	"strings"
)

// firstHour is the hour of the first number of perHour.
const firstHour = 7

// perHour is how many messages an invented group writes in each hour of a day,
// from firstHour until after midnight. The number and both drawings of the front
// page come from it.
//
//nolint:gochecknoglobals // a constant list.
var perHour = [...]int{3, 9, 12, 8, 6, 16, 21, 12, 9, 14, 27, 41, 52, 46, 33, 21, 11, 5, 1}

// exampleDay is that day as the front page draws it.
type exampleDay struct {
	// Messages is how many there were.
	Messages int
	// Wide and Narrow are the day over its hours, one line for each message.
	Wide, Narrow hourChart
	// Thirds are the messages one after another, cut in three.
	Thirds []string
}

// moment is a message that the bot answered: the hour it came in, and how many came
// before it in that hour.
type moment struct {
	hour, before int
}

// hourChart is a drawing of the messages, stacked over the hour they came in.
type hourChart struct {
	Width, Height int
	// Base is where the stacks stand.
	Base int
	// Rest and Answered are the paths of the messages.
	Rest, Answered string
	Hours          []hourLabel
	Notes          []note
}

type hourLabel struct {
	X    int
	Text string
}

// note says what happened at a message, at the top of a line that leads to it.
type note struct {
	X, Top, Bottom int
	Time, Text     string
}

// grid is how a chart is laid out.
type grid struct {
	width, height, base int
	// left is where the first hour starts, column how wide an hour is, and line how
	// high a message is, with the space under it.
	left, column, line int
}

func (g grid) x(hour int) int { return g.left + (hour-firstHour)*g.column }

func (g grid) y(before int) int { return g.base - (before+1)*g.line }

func newExampleDay() exampleDay {
	const (
		// The two upper notes are far enough apart to share a height.
		upper, lower = 24, 56

		wideHours, narrowHours = 2, 6
	)

	answered := []moment{{12, 11}, {17, 5}, {18, 0}, {22, 2}}

	wide := grid{width: 1440, height: 760, base: 720, left: 58, column: 70, line: 12} //nolint:mnd // each is named.
	narrow := grid{width: 390, height: 290, base: 262, left: 20, column: 18, line: 5} //nolint:mnd // each is named.

	day := exampleDay{Wide: wide.chart(answered, wideHours), Narrow: narrow.chart(answered, narrowHours)}

	for index, one := range []note{
		{Top: upper, Time: "17:12", Text: "Dani asks for a reminder"},
		{Top: lower, Time: "18:00", Text: "It reminds Dani"},
		{Top: upper, Time: "22:04", Text: "Rosa has it search the web"},
	} {
		at := answered[index+1]
		one.X, one.Bottom = wide.x(at.hour), wide.y(at.before)
		day.Wide.Notes = append(day.Wide.Notes, one)
	}

	for _, messages := range perHour {
		day.Messages += messages
	}

	day.Thirds = thirds(day.Messages)

	return day
}

// chart draws the day, with the time at every so many hours.
func (g grid) chart(answered []moment, every int) hourChart {
	var rest, lit strings.Builder

	for index, messages := range perHour {
		hour := firstHour + index

		for before := range messages {
			path := &rest
			if isAnswered(answered, moment{hour, before}) {
				path = &lit
			}

			fmt.Fprintf(path, "M%d %dh%d", g.x(hour), g.y(before), length(index*60+before, g.column))
		}
	}

	chart := hourChart{Width: g.width, Height: g.height, Base: g.base, Rest: rest.String(), Answered: lit.String()}

	for index := 0; index < len(perHour); index += every {
		hour := firstHour + index
		chart.Hours = append(chart.Hours, hourLabel{X: g.x(hour), Text: fmt.Sprintf("%02d:00", hour%24)}) //nolint:mnd // a day.
	}

	return chart
}

func isAnswered(answered []moment, message moment) bool {
	return slices.Contains(answered, message)
}

// length is how long the line of a message is, from a third to nine tenths of the
// room. It looks random, and is the same each time.
func length(message, room int) int {
	const (
		steps = 1009
		mixed = 7919
	)

	// Squares do not repeat in a way that the eye finds, as multiples do.
	step := (message*message*mixed + message) % steps

	return room/3 + step*room*17/steps/30
}

// thirds draws the messages as one row of upright lines, in three pieces that meet
// at their edges. The first message of each is one that the summary is about, and
// stands out.
func thirds(messages int) []string {
	const (
		pitch, bottom, tallest = 4, 100, 60
		pieces                 = 3
	)

	paths := make([]string, 0, pieces)

	for piece := range pieces {
		var path strings.Builder

		first, next := piece*messages/pieces, (piece+1)*messages/pieces

		for message := first + 1; message < next; message++ {
			fmt.Fprintf(&path, "M%d %dV%d", (message-first)*pitch+2, bottom, bottom-length(message, tallest)) //nolint:mnd // half the pitch.
		}

		paths = append(paths, path.String())
	}

	return paths
}

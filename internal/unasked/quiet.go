package unasked

import (
	"fmt"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const lastHour = 23

// Quiet are the hours in which a bot says nothing that nobody asked for. A form can
// embed them.
type Quiet struct {
	QuietFrom int `about:"An hour from 0 to 23, on the clock of the chat"           json:"quietFrom" label:"Quiet from"`
	QuietTo   int `about:"An hour from 0 to 23. The same hour twice is never quiet" json:"quietTo"   label:"Quiet until"`
}

// UsualQuiet is the night, for a chat where nobody chose other hours.
func UsualQuiet() Quiet {
	return Quiet{QuietFrom: 23, QuietTo: 8} //nolint:mnd // The fields name them.
}

// CheckHours refuses hours that no clock has.
func (q *Quiet) CheckHours() error {
	if min(q.QuietFrom, q.QuietTo) < 0 || max(q.QuietFrom, q.QuietTo) > lastHour {
		return messaging.Refuse("Each quiet hour must be from 0 to %d.", lastHour)
	}

	return nil
}

// QuietHours are the hours to stay silent in, as the operator reads them.
func (q *Quiet) QuietHours() string {
	if q.QuietFrom == q.QuietTo {
		return "Never"
	}

	return fmt.Sprintf("%02d:00 to %02d:00", q.QuietFrom, q.QuietTo)
}

// IsQuiet reports whether to stay silent at now, on its own clock. The quiet hours
// can go past midnight.
func (q *Quiet) IsQuiet(now time.Time) bool {
	hour := now.Hour()

	if q.QuietFrom <= q.QuietTo {
		return hour >= q.QuietFrom && hour < q.QuietTo
	}

	return hour >= q.QuietFrom || hour < q.QuietTo
}

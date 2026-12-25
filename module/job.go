package module

import (
	"context"
	"net/http"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// Job is work a bot does on its own while it runs, with no message to answer.
// The offline REPL runs no jobs.
type Job struct {
	// Name identifies the job in the log.
	Name string
	// Every is the time between two runs. The first run is one Every after the
	// bot starts.
	Every time.Duration
	// Always runs the job while its module is switched off too, for one that deletes
	// what the bot must not keep any longer.
	Always bool
	// Run does the work due at now. An error is logged and the job runs again at
	// its next turn. A run that takes longer than Every delays the next one.
	Run func(ctx context.Context, transport messaging.Transport, now time.Time) error
}

// Hook is an HTTP request a bot answers while it runs, so another program can
// make it act. The bot sets HTTP, and every request carries the operator's
// token. The offline REPL answers none.
type Hook struct {
	// Pattern is an http.ServeMux pattern with a method, such as "POST /tasks".
	Pattern string
	// Public lets requests without the token in, for a service that signs what it
	// sends or a browser that comes back from one. Handle must check who asks before
	// it does anything. A bot with a website answers these without HTTP.
	Public bool
	// Handle answers one request. A *messaging.RefusalError is sent to the client
	// as the reason; any other error is logged and the client learns only that it
	// failed.
	Handle func(request *http.Request, transport messaging.Transport) (Response, error)
}

// Response is the answer to a request: a status and a body sent as JSON.
type Response struct {
	Status int
	Body   any
	// Notice is what a person in a browser reads instead of Body.
	Notice *Notice
}

// Notice is a page of a title and a sentence. Both are plain text.
type Notice struct {
	Title string
	Text  string
}

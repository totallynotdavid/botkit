package botkittest

import (
	"log/slog"
	"net/http"
	"net/http/httptest"

	"github.com/risinghq/botkit/internal/cli"
)

// Request sends request to the hooks of the bot, which needs no address for it.
// It returns what the hook answers and what the bot did meanwhile. A hook that is
// not public asks for the BOTKIT_HTTP_TOKEN of the room, given with Setting.
func (r *Room) Request(request *http.Request) (*httptest.ResponseRecorder, Answer) {
	r.t.Helper()

	recorder := httptest.NewRecorder()
	log := slog.New(slog.NewTextHandler(r.t.Output(), nil))
	hooks := cli.HookHandler(r.jobs.built.Hooks, r.token, r.jobs.transport, log)

	answer := r.answer(func() { hooks.ServeHTTP(recorder, request.WithContext(r.jobs.ctx)) })

	return recorder, answer
}

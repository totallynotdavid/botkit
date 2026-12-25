package site

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// maxTrips is the most things that one request takes to another chat.
const maxTrips = 200

var (
	errNothingChosen = messaging.Refuse("Choose what to take.")
	errNoDestination = messaging.Refuse("Choose the group it goes to.")
	errTooMuch       = messaging.Refuse("Choose at most %d things at a time.", maxTrips)
)

// cargoView is what the operator chooses from: first a chat, then what it has.
type cargoView struct {
	Chats []module.NamedChat `json:"chats"`
	Stays []stayView         `json:"stays"`
}

type stayView struct {
	Title string `json:"title"`
	Why   string `json:"why"`
}

type cargoOfView struct {
	Kinds []kindView `json:"kinds"`
}

type kindView struct {
	Title     string     `json:"title"`
	OnlyMoves bool       `json:"onlyMoves,omitempty"`
	Loads     []loadView `json:"loads"`
}

type loadView struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	At     any    `json:"at,omitempty"`
}

func (s *site) cargo(request *http.Request) (any, error) {
	chats, err := s.bot.Visit().Chats(request.Context())
	if err != nil {
		return nil, fmt.Errorf("list the chats: %w", err)
	}

	view := cargoView{Chats: chats, Stays: []stayView{}}

	for _, one := range s.bot.Carrier.Cargo {
		if one.Stays != "" {
			view.Stays = append(view.Stays, stayView{Title: one.Title, Why: one.Stays})
		}
	}

	return view, nil
}

// cargoOf lists what the chat in the path has.
func (s *site) cargoOf(request *http.Request) (any, error) {
	view := cargoOfView{Kinds: []kindView{}}

	for _, one := range s.bot.Carrier.Cargo {
		if one.List == nil {
			continue
		}

		loads, err := one.List(request.Context(), messaging.Address(request.PathValue("chat")))
		if err != nil {
			return nil, fmt.Errorf("list the %s of a chat: %w", one.Title, err)
		}

		if len(loads) > 0 {
			view.Kinds = append(view.Kinds, kindView{Title: one.Title, OnlyMoves: one.OnlyMoves, Loads: viewsOfLoads(loads)})
		}
	}

	return view, nil
}

func viewsOfLoads(loads []module.Load) []loadView {
	views := make([]loadView, 0, len(loads))

	for _, load := range loads {
		view := loadView{ID: load.ID, Label: load.Label, Detail: load.Detail}
		if !load.At.IsZero() {
			view.At = cellOf(load.At.Truncate(time.Second))
		}

		views = append(views, view)
	}

	return views
}

type trips struct {
	To    messaging.Address `json:"to"`
	Copy  bool              `json:"copy"`
	Loads []chosenLoad      `json:"loads"`
}

type chosenLoad struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type tripsView struct {
	Done int `json:"done"`
	// Left are those that stay where they are, and why.
	Left []leftView `json:"left"`
}

type leftView struct {
	chosenLoad

	Why string `json:"why"`
}

// carry takes each chosen thing on its own, so that one that does not fit holds no
// other back.
func (s *site) carry(request *http.Request) (any, error) {
	wanted, err := read[trips](request)

	switch {
	case err != nil:
		return nil, err
	case len(wanted.Loads) == 0:
		return nil, errNothingChosen
	case len(wanted.Loads) > maxTrips:
		return nil, errTooMuch
	case wanted.To == "":
		return nil, errNoDestination
	}

	from := messaging.Address(request.PathValue("chat"))
	view := tripsView{Left: []leftView{}}

	for _, load := range wanted.Loads {
		err := s.bot.Carrier.Carry(request.Context(), load.Kind,
			module.Trip{Load: load.ID, From: from, To: wanted.To, IsCopy: wanted.Copy})
		if err != nil {
			view.Left = append(view.Left, leftView{chosenLoad: load, Why: s.whyLeft(request, load.Kind, err)})

			continue
		}

		view.Done++
	}

	s.log.InfoContext(request.Context(), "things taken to another chat on the website",
		"from", from, "to", wanted.To, "copy", wanted.Copy, "done", view.Done, "left", len(view.Left))

	return view, nil
}

func (s *site) whyLeft(request *http.Request, kind string, err error) string {
	refusal, isRefused := errors.AsType[*messaging.RefusalError](err)
	if isRefused {
		return refusal.Text
	}

	s.log.ErrorContext(request.Context(), "thing not taken to another chat", "kind", kind, "error", err)

	return "The bot could not do that. Its log has the reason."
}

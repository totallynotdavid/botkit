package azumi_test

import (
	"slices"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/aitest"
	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	memories  = "Memories"
	checklist = "Checklist items"
	reminding = "Reminders"

	callBank = "Tell Ana to call the bank"
)

func TestTheOperatorTakesThingsToAnotherGroup(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	other := room.In(elsewhere)

	const (
		demo = "The demo is on Friday"
		book = "Book the room"
	)

	tell(other, model, luis, "add_tasks", `{"items":["Sweep"]}`)
	tell(room, model, ana, "remember", `{"text":"`+demo+`"}`)
	tell(room, model, ana, "add_tasks", `{"items":["`+book+`"]}`)
	remind(room, model, `"minutes": 30`)

	here := fake.General
	moved := module.Trip{From: here, To: elsewhere}
	copied := module.Trip{From: here, To: elsewhere, IsCopy: true}

	expectSaid(t, room.Carry(memories, demo, moved), "")
	expectSaid(t, room.Carry(checklist, book, copied), "")
	expectSaid(t, room.Carry(reminding, callBank, moved), "")

	for _, one := range []struct {
		title string
		chat  messaging.Address
		want  []string
	}{
		{memories, here, nil},
		{memories, elsewhere, []string{demo}},
		{checklist, here, []string{book}},
		{checklist, elsewhere, []string{"Sweep", book}},
		{reminding, here, nil},
	} {
		if got := room.Loads(one.title, one.chat); !slices.Equal(got, one.want) {
			t.Errorf("%s has %s %v, want %v", one.chat, one.title, got, one.want)
		}
	}

	model.Next(aitest.Says(bankCall))
	expectSent(t, room.Advance(31*time.Minute), bankCall)
}

func TestAReminderStaysWhereItWouldReplaceAnother(t *testing.T) {
	t.Parallel()

	room, model := newGroup(t, unlimited())
	remind(room, model, `"minutes": 30`)
	remind(room.In(elsewhere), model, `"minutes": 60`)

	here := fake.General

	expectSaid(t, room.Carry(reminding, callBank, module.Trip{From: here, To: elsewhere}),
		"This person already has a reminder in the other chat.")
	expectSaid(t, room.Carry(reminding, callBank, module.Trip{From: here, To: here}), "Choose two different chats.")
	expectSaid(t, room.Carry(reminding, callBank, module.Trip{From: here, To: "nowhere"}), "The bot does not know one of these chats.")

	model.Next(aitest.Says(bankCall))
	expect(t, room.Advance(31*time.Minute), bankCall)
}

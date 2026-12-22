package telegram_test

import (
	"testing"

	"github.com/risinghq/botkit/messaging"
)

const topicOfUpgraded = messaging.Address("-1005:45@telegram")

// Telegram gives a group that becomes a supergroup another ID. The bot's data
// is kept under the first one.
func TestUpgradedGroupKeepsItsAddress(t *testing.T) {
	t.Parallel()

	const newID = -1009

	notices := map[string]object{
		"in the old group": {"migrate_to_chat_id": newID},
		"in the new group": {"migrate_from_chat_id": -1005, "chat": object{"id": newID, "type": "supergroup"}},
	}
	for name, notice := range notices {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := connected(t)
			service.updates <- fromAna(notice)

			service.checkEventsOfUpgraded(newID)
			service.checkCallsToUpgraded("-1009")

			service.client.Disconnect()
			service.start()

			err := service.connect(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			service.event()
			service.checkEventsOfUpgraded(newID)
			service.checkCallsToUpgraded("-1009")
		})
	}
}

func (s *service) checkEventsOfUpgraded(newID int) {
	s.t.Helper()

	event := s.receive(fromAna(object{
		"text": "hi", "chat": object{"id": newID, "type": "supergroup"}, "is_topic_message": true, "message_thread_id": 45,
	}))

	got, ok := event.(messaging.MessageReceived)
	if !ok || got.Message.Chat != topicOfUpgraded || got.Message.Community != group {
		s.t.Fatalf("got %+v, want a message in %s of %s", event, topicOfUpgraded, group)
	}

	joined := s.receive(fromAna(object{
		"chat": object{"id": newID, "type": "supergroup"}, "new_chat_members": []object{person(12, "Luis", "")},
	}))
	if join, ok := joined.(messaging.MemberJoined); !ok || join.Community != group || join.Lobby != group {
		s.t.Errorf("got %+v, want a person who joined %s", joined, group)
	}
}

func (s *service) checkCallsToUpgraded(newID string) {
	s.t.Helper()

	_, err := s.client.SendText(s.t.Context(), topicOfUpgraded, "hello")
	if err != nil {
		s.t.Fatal(err)
	}

	sent := s.sent("sendMessage")
	if last := sent[len(sent)-1].fields; last["chat_id"] != newID || last["message_thread_id"] != "45" {
		s.t.Errorf("sent to %v, want topic 45 of the new group", last)
	}

	where, err := s.client.FindAnnouncements(s.t.Context(), group)
	if err != nil || where.Address != group {
		s.t.Errorf("FindAnnouncements = %+v, %v, want %s", where, err, group)
	}

	asked := s.sent("getChat")
	if last := asked[len(asked)-1].fields; last["chat_id"] != newID {
		s.t.Errorf("looked up %v, want the new group", last)
	}
}

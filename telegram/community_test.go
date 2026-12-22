package telegram_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/messaging"
)

func TestFindMember(t *testing.T) {
	t.Parallel()

	service := connected(t)

	_, err := service.client.FindMember(t.Context(), group, "@ana_p")
	if err == nil {
		t.Error("found a username that the bot never saw")
	}

	service.receive(fromAna(object{"text": "hi"}))

	found := messaging.Entity{Address: ana, Name: "Ana", Mention: "@ana_p"}

	for _, ref := range []string{"@ANA_P", "@11", "11@telegram"} {
		got, err := service.client.FindMember(t.Context(), group, ref)
		if err != nil || got != found {
			t.Errorf("FindMember(%s) = %+v, %v, want Ana", ref, got, err)
		}
	}

	// Ana gave up the username, so it may be someone else's now.
	service.mu.Lock()
	service.members["11"] = object{"status": "member", "user": person(11, "Ana", "ana_new")}
	service.mu.Unlock()

	_, err = service.client.FindMember(t.Context(), group, "@ana_p")
	if err == nil {
		t.Error("found Ana by a username she no longer has")
	}
}

func TestAuthorize(t *testing.T) {
	t.Parallel()

	const (
		creator = messaging.Address("21@telegram")
		gone    = messaging.Address("99@telegram")
	)

	tests := []struct {
		name          string
		actor, target messaging.Address
		action        messaging.Action
		refusal       string
	}{
		{"admin kicks a member", admin, ana, messaging.KickMember, ""},
		{"creator changes the group", creator, "", messaging.ManageCommunity, ""},
		{"member", ana, luis, messaging.KickMember, "You need to be an admin"},
		{"someone who left", gone, luis, messaging.KickMember, "You need to be an admin"},
		{"admin without the right", admin, "", messaging.ManageCommunity, "Change Group Info"},
		{"bot without the right", creator, "", messaging.InvitePeople, "I need to be an admin"},
		{"target is an admin", creator, admin, messaging.TimeOutMember, "admin of the group"},
		{"target left", admin, gone, messaging.WarnMember, "no longer here"},
		{"roles", creator, ana, messaging.GrantRole, "don't have that"},
	}
	service := connected(t)

	for _, test := range tests {
		err := service.client.Authorize(t.Context(), group, test.actor, test.action, test.target)

		if test.refusal == "" && err != nil || test.refusal != "" && (err == nil || !strings.Contains(err.Error(), test.refusal)) {
			t.Errorf("%s: got %v, want %q", test.name, err, test.refusal)
		}
	}
}

// A ban in a supergroup would keep the member from coming back.
func TestKick(t *testing.T) {
	t.Parallel()

	for kind, method := range map[string]string{"supergroup": "unbanChatMember", "group": "banChatMember"} {
		service := connected(t)
		service.kind = kind

		err := service.client.Kick(t.Context(), group, ana, "spam")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}

		sent := service.sent(method)
		if len(sent) != 1 || sent[0].fields["user_id"] != "11" || sent[0].fields["only_if_banned"] != "" {
			t.Errorf("%s: sent %v with %s, want one for Ana", kind, sent, method)
		}
	}
}

func TestTimeOut(t *testing.T) {
	t.Parallel()

	service := connected(t)
	now := time.Now()

	// Telegram takes less than 30 seconds as forever.
	err := service.client.TimeOut(t.Context(), group, ana, now.Add(5*time.Second), "")
	if err != nil {
		t.Fatal(err)
	}

	err = service.client.TimeOut(t.Context(), group, ana, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("restrictChatMember")
	if len(sent) != 2 {
		t.Fatalf("sent %v, want a time-out and its end", sent)
	}

	until, err := strconv.ParseInt(sent[0].fields["until_date"], 10, 64)
	if err != nil || until < now.Add(30*time.Second).Unix() || strings.Contains(sent[0].fields["permissions"], "true") {
		t.Errorf("timed out with %v", sent[0].fields)
	}

	if !strings.Contains(sent[1].fields["permissions"], `"can_send_messages":true`) || sent[1].fields["until_date"] != "" {
		t.Errorf("lifted with %v", sent[1].fields)
	}

	err = service.client.TimeOut(t.Context(), group, ana, now.AddDate(2, 0, 0), "")
	if err == nil {
		t.Error("a time-out of two years was accepted, which Telegram takes as forever")
	}
}

func TestInviteAndAnnouncements(t *testing.T) {
	t.Parallel()

	service := connected(t)

	invite, err := service.client.Invite(t.Context(), group, group)
	if err != nil || invite.Link != "https://t.me/+abc" || invite.Lasts <= 0 {
		t.Errorf("Invite = %+v, %v", invite, err)
	}

	where, err := service.client.FindAnnouncements(t.Context(), group)
	if err != nil || where.Address != group || where.Name != "Reading club" {
		t.Errorf("FindAnnouncements = %+v, %v", where, err)
	}
}

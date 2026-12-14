package whatsapp_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	newsJID    = "120363000000000099@newsletter"
	newsInvite = "0029VaNews"
	newsLink   = whatsmeow.NewsletterLinkPrefix + newsInvite
)

// channelServer is WhatsApp's side of one channel, in which the bot's account
// has role.
type channelServer struct{ role types.NewsletterRole }

func (s channelServer) GetNewsletterInfo(_ context.Context, channel types.JID) (*types.NewsletterMetadata, error) {
	if channel != jid(newsJID) {
		return nil, whatsmeow.ErrIQNotFound
	}

	info := s.metadata()
	info.ViewerMeta = &types.NewsletterViewerMetadata{Role: s.role}

	return info, nil
}

// GetNewsletterInfoWithInvite leaves out the role, as WhatsApp does.
func (s channelServer) GetNewsletterInfoWithInvite(
	_ context.Context, invite string,
) (*types.NewsletterMetadata, error) {
	if invite != newsInvite {
		return nil, whatsmeow.ErrIQNotFound
	}

	return s.metadata(), nil
}

func (s channelServer) CreateNewsletter(
	context.Context, whatsmeow.CreateNewsletterParams,
) (*types.NewsletterMetadata, error) {
	return s.metadata(), nil
}

func (s channelServer) DeleteNewsletter(_ context.Context, channel types.JID) error {
	if channel != jid(newsJID) {
		return whatsmeow.ErrIQNotFound
	}

	return nil
}

func (s channelServer) metadata() *types.NewsletterMetadata {
	return &types.NewsletterMetadata{
		ID: jid(newsJID),
		ThreadMeta: types.NewsletterThreadMetadata{
			InviteCode: newsInvite, Name: types.NewsletterText{Text: "News"},
		},
	}
}

func withChannel(t *testing.T, role types.NewsletterRole, listed ...string) *whatsapp.Client {
	t.Helper()

	client, _ := pairedOffline(t, filepath.Join(t.TempDir(), "bot.db"))
	client.UseChannels(channelServer{role}, listed...)

	return client
}

func TestAListedChannelIsFoundByItsLink(t *testing.T) {
	t.Parallel()

	for _, role := range []types.NewsletterRole{types.NewsletterRoleOwner, types.NewsletterRoleAdmin} {
		client := withChannel(t, role, newsInvite)

		for _, link := range []string{
			newsLink, newsLink + "/", newsLink + "?utm_source=share", "https://www.whatsapp.com/channel/" + newsInvite,
		} {
			channel, err := client.FindBroadcast(t.Context(), link)
			if err != nil || channel.Address != newsJID || channel.Name != "News" || channel.Own {
				t.Errorf("as %s, FindBroadcast(%q) = %+v, %v, want the channel News, open to all", role, link, channel, err)
			}
		}
	}
}

func TestAChannelTheBotMayNotPostInIsRefused(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		role   types.NewsletterRole
		listed []string
		link   string
		reason string
	}{
		"not listed":     {types.NewsletterRoleOwner, nil, newsLink, whatsapp.KeyChannels},
		"not an admin":   {types.NewsletterRoleSubscriber, []string{newsInvite}, newsLink, "must be an admin"},
		"another link":   {types.NewsletterRoleOwner, []string{newsInvite}, "https://example.com/channel/x", "not the link"},
		"a group's link": {types.NewsletterRoleOwner, []string{newsInvite}, "https://chat.whatsapp.com/abc", "not the link"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := withChannel(t, test.role, test.listed...).FindBroadcast(t.Context(), test.link)

			refusal, ok := errors.AsType[*messaging.RefusalError](err)
			if !ok || !strings.Contains(refusal.Text, test.reason) {
				t.Errorf("FindBroadcast() = %v, want a refusal with %q", err, test.reason)
			}
		})
	}
}

func TestAChannelTakenOffTheListGetsNoMorePosts(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		role    types.NewsletterRole
		listed  []string
		refused bool
	}{
		"listed":       {types.NewsletterRoleOwner, []string{newsInvite}, false},
		"taken off":    {types.NewsletterRoleOwner, nil, true},
		"not an admin": {types.NewsletterRoleSubscriber, []string{newsInvite}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The client is offline, so a post that is allowed fails later.
			err := withChannel(t, test.role, test.listed...).SendText(t.Context(), newsJID, "Hello")

			_, refused := errors.AsType[*messaging.RefusalError](err)
			if err == nil || refused != test.refused {
				t.Errorf("SendText() = %v, want refused to be %t", err, test.refused)
			}
		})
	}
}

func TestTheListOfChannelsTakesOnlyTheirLinks(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]error{
		"":                                nil,
		newsLink + ", " + newsLink + "/":  nil,
		newsLink + ", " + newsJID:         whatsapp.ErrInvalidChannel,
		"https://chat.whatsapp.com/Group": whatsapp.ErrInvalidChannel,
	} {
		env := config.New(func(key string) (string, bool) { return value, key == whatsapp.KeyChannels })
		whatsapp.Platform().Configure(env)

		err := env.Err()
		if !errors.Is(err, want) {
			t.Errorf("%s=%q: Err() = %v, want %v", whatsapp.KeyChannels, value, err, want)
		}
	}
}

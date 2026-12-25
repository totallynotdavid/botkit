package discord

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/messaging"
)

const (
	// answerLifetime is how long an answer can use the interaction. Discord
	// allows 15 minutes; a later answer is an ordinary message.
	answerLifetime = 14 * time.Minute
	// deferTimeout is how long Discord waits for the first response.
	deferTimeout = 3 * time.Second
)

// interaction is a slash command or a pressed button that can still be answered.
// The user sees a slash command as "thinking" until then.
type interaction struct {
	application snowflake.ID
	token       string
	expires     time.Time
	// private is set when only the user sees the answers.
	private bool

	// mu orders the answers and guards answered.
	mu sync.Mutex
	// answered is whether the first answer has replaced the "thinking" notice.
	answered bool
}

// interactions holds those that can still be answered, by the ID of the message
// the app received for them.
type interactions struct {
	mu   sync.Mutex
	open map[string]*interaction
}

func (i *interactions) add(message string, added *interaction) {
	i.mu.Lock()
	defer i.mu.Unlock()

	now := time.Now()

	for id, known := range i.open {
		if now.After(known.expires) {
			delete(i.open, id)
		}
	}

	if i.open == nil {
		i.open = map[string]*interaction{}
	}

	i.open[message] = added
}

// get returns nil for an ordinary message and for an interaction that expired.
func (i *interactions) get(message string) *interaction {
	i.mu.Lock()
	defer i.mu.Unlock()

	found := i.open[message]
	if found == nil || time.Now().After(found.expires) {
		return nil
	}

	return found
}

// onCommand turns a slash command into the message the user would have typed.
func (c *Client) onCommand(running *session, event *events.ApplicationCommandInteractionCreate) {
	data, isSlash := event.Data.(api.SlashCommandInteractionData)
	if !isSlash {
		return
	}

	spec, offered := running.offer(data.CommandName())
	if !offered {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), deferTimeout)
	defer cancel()

	err := event.Respond(api.InteractionResponseTypeDeferredCreateMessage, nil, rest.WithCtx(ctx))
	if err != nil {
		c.log.Warn("could not accept a slash command", slog.String("command", spec.Name), slog.Any("error", err))

		return
	}

	received := picked(event)
	received.Text = typed(spec, data)

	c.interactions.add(received.ID, &interaction{
		application: event.ApplicationID(), token: event.Token(), expires: time.Now().Add(answerLifetime),
	})

	running.emit(messaging.MessageReceived{Message: received})
}

// invocation is what a slash command and a pressed button have in common.
type invocation interface {
	ID() snowflake.ID
	User() api.User
	Member() *api.ResolvedMember
	Channel() api.InteractionChannel
	GuildID() *snowflake.ID
	CreatedAt() time.Time
}

// picked is the message for an interaction, without its text.
func picked(event invocation) messaging.Message {
	user := event.User()
	author := address(user.ID)
	received := messaging.Message{
		ID:       event.ID().String(),
		Chat:     address(event.Channel().ID()),
		Sender:   author,
		User:     author,
		Account:  user.Username + " on Discord",
		PushName: user.EffectiveName(),
		Time:     event.CreatedAt(),
	}

	if server := event.GuildID(); server != nil {
		received.Group = true
		received.Community = address(*server)
	}

	if member := event.Member(); member != nil {
		received.PushName = member.EffectiveName()
	}

	return received
}

// typed writes the options in the order the command declares them. Discord
// shows the required ones first.
func typed(spec messaging.CommandSpec, data api.SlashCommandInteractionData) string {
	words := []string{spec.Typed}

	for _, param := range spec.Params {
		option, filled := data.Option(param.Name)
		if !filled {
			continue
		}

		switch param.Kind {
		case messaging.Member:
			words = append(words, api.UserMention(option.Snowflake()))
		case messaging.Role:
			words = append(words, api.RoleMention(option.Snowflake()))
		case messaging.Channel:
			words = append(words, api.ChannelMention(option.Snowflake()))
		case messaging.Text:
			words = append(words, option.String())
		}
	}

	return strings.Join(words, " ")
}

// ReplyText answers a slash command in its own message, and any other message
// in the channel.
func (c *Client) ReplyText(ctx context.Context, msg messaging.Message, text string) (messaging.Sent, error) {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendText(ctx, msg.Chat, text)
	}

	created, err := c.answer(ctx, asked, textMessages(text))

	return sentTo(msg.Chat, created), err
}

func (c *Client) ReplyImage(ctx context.Context, msg messaging.Message, img messaging.Image) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendImage(ctx, msg.Chat, img)
	}

	_, err := c.answer(ctx, asked, imageMessages(img))

	return err
}

func (c *Client) ReplySticker(ctx context.Context, msg messaging.Message, sticker messaging.Sticker) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendSticker(ctx, msg.Chat, sticker)
	}

	_, err := c.answer(ctx, asked, stickerMessages(sticker))

	return err
}

func (c *Client) ReplyPoll(ctx context.Context, msg messaging.Message, poll messaging.Poll) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendPoll(ctx, msg.Chat, poll)
	}

	_, err := c.answer(ctx, asked, pollMessages(poll))

	return err
}

func (c *Client) ReplyAudio(ctx context.Context, msg messaging.Message, audio messaging.Audio) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendAudio(ctx, msg.Chat, audio)
	}

	_, err := c.answer(ctx, asked, audioMessages(audio))

	return err
}

func (c *Client) ReplyFile(ctx context.Context, msg messaging.Message, file messaging.File) error {
	asked := c.interactions.get(msg.ID)
	if asked == nil {
		return c.SendFile(ctx, msg.Chat, file)
	}

	_, err := c.answer(ctx, asked, fileMessages(file))

	return err
}

// answer sends messages as the answer to asked. The first replaces the
// "thinking" notice and the others follow it. It returns the messages it
// created, also when a later one failed.
func (c *Client) answer(
	ctx context.Context, asked *interaction, messages []api.MessageCreate,
) ([]*api.Message, error) {
	disgo, err := c.connected()
	if err != nil {
		return nil, err
	}

	asked.mu.Lock()
	defer asked.mu.Unlock()

	created := make([]*api.Message, 0, len(messages))

	for i := range messages {
		message := &messages[i]
		message.AllowedMentions = pingUsers()

		if asked.private {
			message.Flags = api.MessageFlagEphemeral
		}

		answer, err := send(ctx, disgo, asked, message)
		if err != nil {
			return created, fmt.Errorf("answer a slash command: %w", err)
		}

		asked.answered = true

		created = append(created, answer)
	}

	return created, nil
}

// send replaces the "thinking" notice with message, or follows the answers
// before it. A press has no notice: what its response would edit is the message
// with the button. A poll cannot be put there by an edit, and Discord puts the
// first follow-up there itself.
func send(
	ctx context.Context, disgo *disgobot.Client, asked *interaction, message *api.MessageCreate,
) (*api.Message, error) {
	if asked.private || asked.answered || message.Poll != nil {
		return disgo.Rest.CreateFollowupMessage( //nolint:wrapcheck // the caller names the operation.
			asked.application, asked.token, *message, rest.WithCtx(ctx))
	}

	return disgo.Rest.UpdateInteractionResponse( //nolint:wrapcheck // as above.
		asked.application, asked.token, api.MessageUpdate{
			Content: &message.Content, Components: &message.Components, Files: message.Files,
			AllowedMentions: message.AllowedMentions,
		}, rest.WithCtx(ctx))
}

// mark shows emoji in place of the "thinking" notice, for a slash command has no
// message to react to. An answer replaces it, and nothing replaces an answer. A
// press, the only private interaction, has no notice: the edit would replace the
// message that carries the button.
func (c *Client) mark(ctx context.Context, asked *interaction, emoji string) error {
	disgo, err := c.connected()
	if err != nil {
		return err
	}

	asked.mu.Lock()
	defer asked.mu.Unlock()

	if asked.private || asked.answered || emoji == "" {
		return nil
	}

	_, err = disgo.Rest.UpdateInteractionResponse(
		asked.application, asked.token, api.MessageUpdate{Content: &emoji}, rest.WithCtx(ctx),
	)
	if err != nil {
		return fmt.Errorf("mark a slash command: %w", err)
	}

	return nil
}

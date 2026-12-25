package yunta

import (
	"context"
	"fmt"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// question is what the model reads of msg: its text and what is attached to it, and
// the message that it replies to.
func (a *answers) question(ctx context.Context, msg messaging.Message, chat *messaging.Chat) ai.Question {
	asked := ai.Question{At: msg.Time, From: module.Preview(msg.PushName), Text: msg.WithoutTag()}
	if asked.Text == "" {
		asked.Text = "(no text)"
	}

	if msg.Media != nil {
		asked.Text = fmt.Sprintf("(sent with %s)\n%s", describe(msg.Media), asked.Text)
	}

	shown := msg.Media

	if msg.Quoted != nil && a.switches.On(quotedFeature) {
		asked.Text = replyingTo(msg.Quoted) + "\n" + asked.Text

		if !isPicture(shown) {
			shown = msg.Quoted.Media
		}
	}

	if isPicture(shown) {
		asked = a.show(ctx, asked, chat, shown)
	}

	return asked
}

// show adds a picture to the question. One that cannot be shown must not cost the
// answer, so the model learns of it instead.
func (a *answers) show(ctx context.Context, asked ai.Question, chat *messaging.Chat, media *messaging.Media) ai.Question {
	data, err := chat.Download(ctx, media)
	if err == nil {
		asked.Picture, err = ai.NewPicture(data)
	}

	if err != nil {
		a.log.WarnContext(ctx, "could not show a picture to the model", "error", err)

		asked.Text += "\n(You cannot see the " + string(media.Kind) + ": it did not open.)"
	}

	return asked
}

func isPicture(media *messaging.Media) bool {
	return media != nil && (media.Kind == messaging.MediaImage || media.Kind == messaging.MediaSticker)
}

func replyingTo(quoted *messaging.Quoted) string {
	replied := "replying to"
	if quoted.FromBot {
		replied = "replying to your own message"
	}

	if quoted.Media == nil {
		return fmt.Sprintf("(%s: %q)", replied, quoted.Text)
	}

	if quoted.FromBot {
		replied += ","
	}

	if quoted.Text == "" {
		return fmt.Sprintf("(%s %s)", replied, describe(quoted.Media))
	}

	return fmt.Sprintf("(%s %s, with the text: %q)", replied, describe(quoted.Media), quoted.Text)
}

// describe says what an attachment is, and whether the model can tell what is in it.
func describe(media *messaging.Media) string {
	if media.IsAudio() {
		return "a voice message or a recording, which you cannot hear"
	}

	switch media.Kind {
	case messaging.MediaImage:
		return "a picture"
	case messaging.MediaSticker:
		return "a sticker"
	case messaging.MediaVideo:
		return "a video, which you cannot see"
	case messaging.MediaAudio, messaging.MediaDocument:
	}

	return "a document, which you cannot open"
}

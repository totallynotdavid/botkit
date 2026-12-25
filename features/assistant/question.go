package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// ask makes the question of msg. The message it replies to is part of it, unless
// the thread has it already. A *messaging.RefusalError tells the user why there
// is no question.
func (h hearing) ask(ctx context.Context, msg messaging.Message, chat *messaging.Chat, inThread bool) (ai.Question, error) {
	text, attached, err := h.read(ctx, chat, msg.WithoutTag(), msg.Media)
	if err != nil {
		return ai.Question{}, err
	}

	if msg.Quoted != nil && !inThread {
		quoted, shown, err := h.read(ctx, chat, msg.Quoted.Text, msg.Quoted.Media)
		if err != nil {
			return ai.Question{}, err
		}

		text = strings.TrimSpace(quote(quoted) + text)

		if attached == nil {
			attached = shown
		}
	}

	asked := ai.Question{At: msg.Time, From: module.Preview(msg.PushName), Text: text}

	switch {
	case attached == nil && text == "":
		return ai.Question{}, messaging.Refuse("Write your question next to my name.")
	case attached == nil:
		return asked, nil
	default:
		return with(ctx, asked, chat, attached)
	}
}

// with adds an attachment to the question, or a note about one that the model
// cannot open.
func with(
	ctx context.Context, asked ai.Question, chat *messaging.Chat, attached *messaging.Media,
) (ai.Question, error) {
	var (
		err        error
		unreadable *messaging.RefusalError
	)

	switch attached.Kind {
	case messaging.MediaImage:
		asked.Picture, err = download(ctx, chat, attached)

		return asked, err
	case messaging.MediaSticker:
		asked.Picture, err = download(ctx, chat, attached)
		if errors.As(err, &unreadable) {
			asked.Text = strings.TrimSpace(asked.Text + "\n\n(There is a sticker with this, which you cannot see.)")

			return asked, nil
		}

		return asked, err
	case messaging.MediaVideo, messaging.MediaAudio, messaging.MediaDocument:
	}

	if asked.Text == "" {
		return ai.Question{}, messaging.Refuse("Write your question next to my name.")
	}

	asked.Text += fmt.Sprintf("\n\n(There is a file of type %s with this, which you cannot open.)", attached.Kind)

	return asked, nil
}

func quote(text string) string {
	if text == "" {
		return ""
	}

	return "I am replying to this message:\n" + text + "\n\n"
}

func download(ctx context.Context, chat *messaging.Chat, media *messaging.Media) (ai.Picture, error) {
	const maxMB = ai.MaxPicture >> 20

	data, err := chat.Download(ctx, media)
	if err != nil {
		return ai.Picture{}, err
	}

	picture, err := ai.NewPicture(data)

	switch {
	case errors.Is(err, ai.ErrPictureTooBig):
		return ai.Picture{}, messaging.Refuse("That picture is too big. I can look at one of up to %d MB.", maxMB)
	case errors.Is(err, ai.ErrNoPicture):
		return ai.Picture{}, messaging.Refuse("I cannot open that picture. Send it as JPEG, PNG, GIF or WebP.")
	default:
		return picture, err
	}
}

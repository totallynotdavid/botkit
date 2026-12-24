package assistant

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

// maxPicture is in bytes. It keeps a request with maxPictures of them, in base64,
// under the 32 MB that the API takes.
const (
	maxPictureMB = 5
	maxPicture   = maxPictureMB << 20
)

type picture struct {
	mime string
	data []byte
}

// question is what the model reads for one message. A picture without text is
// one too.
type question struct {
	at      time.Time
	text    string
	picture picture
}

// ask makes the question of msg. The message it replies to is part of it, unless
// the thread has it already. A *messaging.RefusalError tells the user why there
// is no question.
func (h hearing) ask(ctx context.Context, msg messaging.Message, chat *messaging.Chat, inThread bool) (question, error) {
	text, attached, err := h.read(ctx, chat, msg.WithoutTag(), msg.Media)
	if err != nil {
		return question{}, err
	}

	if msg.Quoted != nil && !inThread {
		quoted, shown, err := h.read(ctx, chat, msg.Quoted.Text, msg.Quoted.Media)
		if err != nil {
			return question{}, err
		}

		text = strings.TrimSpace(quote(quoted) + text)

		if attached == nil {
			attached = shown
		}
	}

	if attached != nil && attached.Kind == messaging.MediaImage {
		shown, err := download(ctx, chat, attached)

		return question{at: msg.Time, text: text, picture: shown}, err
	}

	if text == "" {
		return question{}, messaging.Refuse("Write your question next to my name.")
	}

	if attached != nil {
		text += fmt.Sprintf("\n\n(There is a file of type %s with this, which you cannot open.)", attached.Kind)
	}

	return question{at: msg.Time, text: text}, nil
}

func quote(text string) string {
	if text == "" {
		return ""
	}

	return "I am replying to this message:\n" + text + "\n\n"
}

// download reads the type from the bytes, because the API refuses a picture whose
// type is not the one it was told.
func download(ctx context.Context, chat *messaging.Chat, media *messaging.Media) (picture, error) {
	data, err := chat.Download(ctx, media)
	if err != nil {
		return picture{}, err
	}

	if len(data) > maxPicture {
		return picture{}, messaging.Refuse("That picture is too big. I can look at one of up to %d MB.", maxPictureMB)
	}

	mime := http.DetectContentType(data)
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/gif", "image/webp"}, mime) {
		return picture{}, messaging.Refuse("I cannot open that picture. Send it as JPEG, PNG, GIF or WebP.")
	}

	return picture{mime: mime, data: data}, nil
}

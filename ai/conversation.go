package ai

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	// Moment is how the model reads and writes a time. It has the weekday, because
	// the model can get it wrong.
	Moment = "Monday, 2 January 2006, 15:04"

	// MaxPicture is in bytes. It keeps a request with maxPictures of them, in
	// base64, under the 32 MB that the API takes.
	MaxPicture = 5 << 20
	// maxPictures is how many pictures of a conversation the model sees again. Each
	// one costs as much as pages of text.
	maxPictures = 4
)

var (
	// ErrPictureTooBig is the error of a picture with more than MaxPicture bytes.
	ErrPictureTooBig = errors.New("the picture is too big")
	// ErrNoPicture is the error of data that the model cannot see.
	ErrNoPicture = errors.New("it is not a JPEG, PNG, GIF or WebP picture")
)

// Picture is one that the model can see. The zero value is none.
type Picture struct {
	Mime string
	Data []byte
}

// NewPicture reads the type from the data, because the API refuses a picture whose
// type is not the one it was told.
func NewPicture(data []byte) (Picture, error) {
	if len(data) > MaxPicture {
		return Picture{}, ErrPictureTooBig
	}

	mime := http.DetectContentType(data)
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/gif", "image/webp"}, mime) {
		return Picture{}, ErrNoPicture
	}

	return Picture{Mime: mime, Data: data}, nil
}

// Question is what the model reads for one message. A picture without text is
// one too.
type Question struct {
	// At is when it was asked. The model hears of no time when it is zero.
	At time.Time
	// From is the name of who asked, which many people in a group do.
	From    string
	Text    string
	Picture Picture
}

// Exchange is a question and what the bot did about it. The Answer is empty when a
// tool gave it, such as a sticker.
type Exchange struct {
	Question Question
	Used     Uses
	Answer   string
}

func conversation(past []Exchange, asked Question, zone *time.Location) []anthropic.MessageParam {
	past = slices.Clone(past)
	pictures := 0

	if asked.Picture.Data != nil {
		pictures++
	}

	// Newest first, so that the newest pictures are the ones shown.
	for index := range slices.Backward(past) {
		made := &past[index]
		if made.Question.Picture.Data != nil {
			pictures++
		}

		if pictures > maxPictures {
			made.Question = made.Question.WithoutPicture()
		}
	}

	var turns []anthropic.MessageParam

	for index := range past {
		made := &past[index]
		question := made.Question.blocks(zone)

		// It stands with the question, because the model copies the manner of its own
		// answers and would write such a note itself.
		if searches := made.Used.searches(); searches != "" {
			question = append(question, anthropic.NewTextBlock(searches))
		}

		turns = append(turns, anthropic.NewUserMessage(question...))
		turns = append(turns, made.Used.turns()...)

		if made.Answer != "" {
			turns = append(turns, anthropic.NewAssistantMessage(anthropic.NewTextBlock(made.Answer)))
		}
	}

	return append(turns, asked.turn(zone))
}

// WithoutPicture is q with a note in place of its picture, for a conversation that
// is kept without them.
func (q Question) WithoutPicture() Question {
	if q.Picture.Data == nil {
		return q
	}

	q.Text = strings.TrimSpace("(There was a picture here.)\n\n" + q.Text)
	q.Picture = Picture{}

	return q
}

func (q Question) turn(zone *time.Location) anthropic.MessageParam {
	return anthropic.NewUserMessage(q.blocks(zone)...)
}

func (q Question) blocks(zone *time.Location) []anthropic.ContentBlockParamUnion {
	var blocks []anthropic.ContentBlockParamUnion

	if stamp := q.stamp(zone); stamp != "" {
		blocks = append(blocks, anthropic.NewTextBlock(stamp))
	}

	if q.Picture.Data != nil {
		blocks = append(blocks,
			anthropic.NewImageBlockBase64(q.Picture.Mime, base64.StdEncoding.EncodeToString(q.Picture.Data)))
	}

	if q.Text != "" {
		blocks = append(blocks, anthropic.NewTextBlock(q.Text))
	}

	return blocks
}

// stamp is the time of the question and who asked it. It stays the same when the
// conversation goes on, so that the API reads that from its cache.
func (q Question) stamp(zone *time.Location) string {
	if q.At.IsZero() {
		return ""
	}

	stamp := "(Sent " + q.At.In(cmp.Or(zone, time.UTC)).Format(Moment)
	if q.From != "" {
		stamp += fmt.Sprintf(" by %q", q.From)
	}

	return stamp + ")"
}

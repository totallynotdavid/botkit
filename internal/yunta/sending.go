package yunta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	filesFeature = "files"
	voiceFeature = "voice notes"
	pollsFeature = "polls"

	asPicture  = "picture"
	asVideo    = "video"
	asAudio    = "audio"
	asDocument = "document"

	// maxLinked and maxVideo are sizes in bytes. A longer video would take a phone
	// too long to download.
	maxLinked = 25 << 20
	maxVideo  = 16 << 20

	maxVoiced = 4000

	defaultVoices = "alloy,echo,fable,onyx,nova,shimmer"

	noSpeech = "Speaking did not work. Do not try it again now."

	filesGuide = `Sending files:
- The address is that of the file itself, or of a page about that one file. Never make one up: take it from a search, from the chat, or from a person.
- A GIF goes as a video, so that it moves.
- A PDF, or any other file that people keep, goes as a document with a name.`

	pollsGuide = `Polls:
- When people are choosing between a few things and nobody settles it, a poll does it better than a message. Offer one, or send it when someone asks.
- Write the options as people would say them, each of a few words.`
)

var errNoConverter = messaging.Refuse("I can't convert videos and recordings here. Tell them so.")

// sending is what the bot puts in a chat besides words and stickers.
type sending struct {
	files openweb.Files
	usage usage
	log   *slog.Logger
	// converter is nil on a machine without ffmpeg, and tts in a bot without a
	// server for it.
	converter *media.Converter
	tts       module.Synthesizer
	// voices are those that people can ask for.
	voices []string
}

// equip finds what the bot converts files with.
func (s *sending) equip(ctx context.Context) error {
	converter, err := media.New()
	if errors.Is(err, media.ErrNoFFmpeg) {
		s.log.InfoContext(ctx, "sending videos and voice notes disabled: ffmpeg not found on PATH")

		return nil
	}

	s.converter = converter

	return err
}

// modules are the features that this bot can have on this machine.
func (s *sending) modules() []module.Module {
	files := module.Module{
		Name: filesFeature, About: "Sends pictures, videos, recordings and documents from the web.", Guide: filesGuide,
		Tools: []module.Tool{{
			Name: "send_from_link", Unasked: true,
			Description: "Send a file from the web to the chat. The chat sees it, so do not describe it.",
			Place:       module.InBoth, Run: module.Takes(s.fromLink),
		}},
	}

	polls := module.Module{
		Name: pollsFeature, About: "Asks a chat to vote.", Guide: pollsGuide,
		Tools: []module.Tool{{
			Name: "create_poll", Unasked: true,
			Description: "Ask the chat to vote. The chat shows the poll and its votes, so do not repeat it.",
			Place:       module.InBoth, Run: module.Takes(ask),
		}},
	}

	if s.converter == nil || s.tts == nil {
		return []module.Module{files, polls}
	}

	voice := module.Module{
		Name: voiceFeature, About: "Speaks.", Guide: s.voiceGuide(),
		Tools: []module.Tool{{
			Name: "send_voice_note", Unasked: true,
			Description: "Say something aloud as a voice note, when someone asks to hear it or when it is better heard, " +
				"such as a story or how a word sounds. The chat hears it, so do not write it too.",
			Place: module.InBoth, Run: module.Takes(s.speak),
		}},
	}

	return []module.Module{files, polls, voice}
}

type linkedFile struct {
	Address string `about:"The address of the file"`
	As      string `about:"How the chat shows it"                                         choices:"picture,video,audio,document"`
	Caption string `about:"A short line under it. Audio has none"                         optional:"true"`
	Name    string `about:"The name of a document with its extension, such as report.pdf" optional:"true"`
}

func (s *sending) fromLink(ctx context.Context, req module.Request, asked linkedFile) (string, error) {
	switch asked.As {
	case asPicture:
		return s.picture(ctx, req, asked)
	case asVideo:
		return s.video(ctx, req, asked)
	case asAudio:
		return s.audio(ctx, req, asked)
	default:
		return s.document(ctx, req, asked)
	}
}

func (s *sending) picture(ctx context.Context, req module.Request, asked linkedFile) (string, error) {
	file, err := s.get(ctx, asked.Address, openweb.Image)
	if err != nil {
		return "", err
	}

	picture := messaging.Image{Data: file.Data, MIME: file.Type, Caption: asked.Caption}

	// Not every app shows the other types.
	if file.Type != "image/jpeg" && file.Type != "image/png" && s.converter != nil {
		picture.Data, err = s.converter.ToJPEG(ctx, file.Data)
		if err != nil {
			return "", forgive(ctx, s.log, err, "That picture does not open. Try another one.")
		}

		picture.MIME = media.PictureMIME
	}

	return "Sent the picture.", req.Chat.SendImage(ctx, picture)
}

func (s *sending) video(ctx context.Context, req module.Request, asked linkedFile) (string, error) {
	if s.converter == nil {
		return "", errNoConverter
	}

	limits, err := req.Chat.Limits()
	if err != nil {
		return "", err
	}

	file, err := s.get(ctx, asked.Address, openweb.Video, openweb.Image)
	if err != nil {
		return "", err
	}

	made, err := s.converter.ToVideo(ctx, file.Data, min(maxVideo, limits.File))
	if errors.Is(err, media.ErrTooLarge) {
		return "", messaging.Refuse("That video is too long or too detailed to send. Try another one.")
	}

	if err != nil {
		return "", forgive(ctx, s.log, err, "That video does not open. Try another one.")
	}

	err = req.Chat.SendFile(ctx, messaging.File{
		Name: "video.mp4", MIME: media.VideoMIME, Data: made.Data, Caption: asked.Caption, Video: &made.Video,
	})
	if err != nil {
		return "", err
	}

	if made.Cut {
		return fmt.Sprintf("Sent the first %d minutes of the video. Say that it is longer.", media.VideoSeconds/60), nil //nolint:mnd // seconds.
	}

	return "Sent the video.", nil
}

func (s *sending) audio(ctx context.Context, req module.Request, asked linkedFile) (string, error) {
	if s.converter == nil {
		return "", errNoConverter
	}

	file, err := s.get(ctx, asked.Address, openweb.Audio, openweb.Video)
	if err != nil {
		return "", err
	}

	sound, err := s.converter.ToMusic(ctx, file.Data)
	if err != nil {
		return "", forgive(ctx, s.log, err, "That recording does not open. Try another one.")
	}

	return "Sent the recording.", sendAudio(ctx, req.Chat, &sound, false)
}

func (s *sending) document(ctx context.Context, req module.Request, asked linkedFile) (string, error) {
	name := strings.TrimSpace(asked.Name)
	if name == "" || strings.ContainsAny(name, "/\\\n") {
		return "", messaging.Refuse("A document needs a name with its extension, such as report.pdf.")
	}

	file, err := s.files.Get(ctx, asked.Address, maxLinked)
	if err != nil {
		return "", err
	}

	return "Sent the document.", req.Chat.SendFile(ctx, messaging.File{
		Name: name, MIME: file.Type, Data: file.Data, Caption: asked.Caption,
	})
}

// get fetches a file that is of one of kinds.
func (s *sending) get(ctx context.Context, address string, kinds ...string) (openweb.File, error) {
	file, err := s.files.Get(ctx, address, maxLinked, kinds...)
	if err != nil {
		return openweb.File{}, err
	}

	kind, _, _ := strings.Cut(file.Type, "/")
	if !slices.Contains(kinds, kind) {
		return openweb.File{}, messaging.Refuse("That is a file of type %s, not one to send so.", file.Type)
	}

	return file, nil
}

type spokenNote struct {
	Text     string `about:"What to say, in up to 4000 characters: words as they are spoken, without formatting, links or emoji"`
	Language string `about:"The language of the text, as two letters such as es"`
	Voice    string `about:"One of the voices of your guide"                                                                     optional:"true"`
	Manner   string `about:"How to say it, such as slowly and warmly"                                                            optional:"true"`
}

func (s *sending) voiceGuide() string {
	return "Voice notes:\n" +
		"- Your voices are " + strings.Join(s.voices, ", ") + ". Leave the voice out unless one fits better or someone asks for it.\n" +
		"- Speak the language of the chat. Write numbers and abbreviations as they sound."
}

func (s *sending) speak(ctx context.Context, req module.Request, asked spokenNote) (string, error) {
	words := module.Utterance{
		Text: strings.TrimSpace(asked.Text), Language: asked.Language, Voice: asked.Voice, Manner: asked.Manner,
	}
	length := utf8.RuneCountInString(words.Text)

	switch {
	case length == 0:
		return "", messaging.Refuse("There is nothing to say.")
	case length > maxVoiced:
		return "", messaging.Refuse("A voice note says at most %d characters.", maxVoiced)
	case words.Voice != "" && !slices.Contains(s.voices, words.Voice):
		return "", messaging.Refuse("There is no such voice. Choose one of: %s.", strings.Join(s.voices, ", "))
	}

	said, err := s.tts.Synthesize(ctx, words)
	if errors.Is(err, speech.ErrLanguage) {
		return "", messaging.Refuse("I can't speak that language.")
	}

	if err != nil {
		return "", forgive(ctx, s.log, err, noSpeech)
	}

	s.usage.count(ctx, spoke(length), req.Message.Time)

	note, err := s.converter.ToOggOpus(ctx, said)
	if err != nil {
		return "", forgive(ctx, s.log, err, noSpeech)
	}

	return "Sent the voice note.", sendAudio(ctx, req.Chat, &note, true)
}

func sendAudio(ctx context.Context, chat *messaging.Chat, sound *media.Audio, isVoiceNote bool) error {
	err := chat.SendAudio(ctx, messaging.Audio{
		Data: sound.Data, MIME: sound.MIME, Seconds: sound.Seconds, VoiceNote: isVoiceNote,
	})
	if errors.Is(err, messaging.ErrNoAudio) {
		return messaging.Refuse("This chat takes no recordings.")
	}

	return err
}

type vote struct {
	Question string   `about:"What to vote on"`
	Options  []string `about:"2 to 12 options"`
	Several  bool     `about:"Whether a person may choose more than one" optional:"true"`
}

// ask sends a poll without the options that are empty or there twice, which a
// model writes now and then.
func ask(ctx context.Context, req module.Request, asked vote) (string, error) {
	poll := messaging.Poll{Question: strings.TrimSpace(asked.Question), Several: asked.Several}

	for _, option := range asked.Options {
		option = strings.TrimSpace(option)
		if option != "" && !slices.Contains(poll.Options, option) {
			poll.Options = append(poll.Options, option)
		}
	}

	return "Sent the poll.", req.Chat.SendPoll(ctx, poll)
}

// forgive turns a failure of a file or of a service into words for the model, which
// can then do something else. An answer that ran out of time stays a failure.
func forgive(ctx context.Context, log *slog.Logger, err error, words string) error {
	if _, isRefusal := errors.AsType[*messaging.RefusalError](err); isRefusal || ctx.Err() != nil {
		return err
	}

	log.WarnContext(ctx, "could not make what a chat asked for", "error", err)

	return messaging.Refuse("%s", words)
}

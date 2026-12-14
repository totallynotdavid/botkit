package community_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/internal/media"
	"github.com/totallynotdavid/botkit/internal/speech"
)

func openSpeaking(t *testing.T, status int, audio []byte) *room {
	t.Helper()

	service := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/audio/speech" {
			t.Errorf("path = %q, want /v1/audio/speech", req.URL.Path)
		}

		writer.WriteHeader(status)

		_, err := writer.Write(audio)
		if err != nil {
			t.Errorf("write audio: %v", err)
		}
	}))
	t.Cleanup(service.Close)

	server := fake.NewServer()
	tts := speech.NewTTS(config.TTS{URL: service.URL + "/v1", Key: "secret", Model: "tts-1", Voice: "alloy"})

	return runTTS(t, server, tts)
}

func assertVoiceNote(t *testing.T, got answer) {
	t.Helper()

	if got.reaction != done || len(got.replies) != 1 || got.replies[0].Audio == nil {
		t.Fatalf("got %+v, want one audio reply and %s", got, done)
	}

	audio := got.replies[0].Audio
	if !audio.VoiceNote || audio.Seconds < 1 || audio.MIME != media.OpusMIME {
		t.Fatalf("got Audio=%+v, want VoiceNote=true Seconds>=1 MIME=%q", audio, media.OpusMIME)
	}

	info := probeMedia(t, audio.Data)
	if info.AudioCodec != "opus" || info.Channels != 1 || info.SampleRate != 48000 {
		t.Errorf("probed %+v, want mono 48kHz opus", info)
	}
}

func TestWithoutTTSServerThereIsNoSayCommand(t *testing.T) {
	t.Parallel()

	chat := open(t)

	if got := chat.says(t, fake.Ana, "!say hello"); len(got.replies) != 0 || got.reaction != "" {
		t.Errorf("say without server got %+v, want no answer", got)
	}

	help := chat.says(t, fake.Ana, "!help")
	if len(help.replies) != 1 || strings.Contains(help.replies[0].Text, "say") {
		t.Errorf("help got %+v, want it without say", help)
	}
}

func TestSaySynthesizesAndEncodesOggOpusVoiceNote(t *testing.T) {
	t.Parallel()

	wav := buildMediaFixture(t,
		"-f", "lavfi", "-i", "sine=frequency=520:duration=2",
		"-ac", "1", "-ar", "22050", "tts.wav",
	)
	chat := openSpeaking(t, http.StatusOK, wav)
	assertVoiceNote(t, chat.says(t, fake.Ana, "!say Good morning everyone"))
}

func TestSayValidationAndUpstreamFailure(t *testing.T) {
	t.Parallel()

	chat := openSpeaking(t, http.StatusBadGateway, []byte("down"))

	empty := chat.says(t, fake.Ana, "!say")
	if empty.reaction != failed || len(empty.replies) != 1 || !strings.Contains(empty.replies[0].Text, "!help say") {
		t.Errorf("empty say got %+v, want usage hint", empty)
	}

	tooLong := chat.says(t, fake.Ana, "!say "+strings.Repeat("a", 501))
	if tooLong.reaction != failed || len(tooLong.replies) != 1 ||
		!strings.Contains(tooLong.replies[0].Text, "500 characters") {
		t.Errorf("long say got %+v, want length refusal", tooLong)
	}

	upstreamErr := chat.says(t, fake.Ana, "!say Hello")
	if upstreamErr.reaction != failed || len(upstreamErr.replies) != 0 {
		t.Errorf("upstream failure got %+v, want %s with no reply text", upstreamErr, failed)
	}
}

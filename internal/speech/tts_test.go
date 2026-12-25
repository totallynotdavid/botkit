package speech_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/speech"
	"github.com/risinghq/botkit/module"
)

const testTTSModel = "tts-1"

func TestNewTTSNilWhenEmpty(t *testing.T) {
	t.Parallel()

	if client := speech.NewTTS(config.TTS{}); client != nil {
		t.Errorf("NewTTS(empty) = %v, want nil", client)
	}
}

func assertTTSRequest(t *testing.T, req *http.Request) {
	t.Helper()

	if req.URL.Path != "/v1/audio/speech" {
		t.Errorf("path = %q, want /v1/audio/speech", req.URL.Path)
	}

	if got := req.Header.Get("Authorization"); got != "Bearer tts-secret" {
		t.Errorf("Authorization = %q, want Bearer tts-secret", got)
	}

	body, err := io.ReadAll(req.Body)
	if err != nil {
		t.Errorf("read body: %v", err)

		return
	}

	var payload map[string]string

	err = json.Unmarshal(body, &payload)
	if err != nil {
		t.Errorf("unmarshal body: %v", err)

		return
	}

	// OpenAI may refuse a field it does not know, so no language goes to a server without them.
	want := map[string]string{
		"model": testTTSModel, "input": "hello world", "voice": "nova", "response_format": "wav", "instructions": "slowly",
	}
	if !maps.Equal(payload, want) {
		t.Errorf("payload = %v, want %v", payload, want)
	}
}

func TestSynthesizeRequestAndResponse(t *testing.T) {
	t.Parallel()

	wantAudio := []byte("OggS-audio-bytes")

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		assertTTSRequest(t, req)

		_, err := writer.Write(wantAudio)
		if err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	client := speech.NewTTS(config.TTS{
		URL: server.URL + "/v1/", Key: "tts-secret", Model: testTTSModel, Voice: "alloy",
	})

	got, err := client.Synthesize(t.Context(), module.Utterance{
		Text: "hello world", Language: "en", Voice: "nova", Manner: "slowly",
	})
	if err != nil {
		t.Fatalf("Synthesize() error = %v", err)
	}

	if !bytes.Equal(got, wantAudio) {
		t.Errorf("audio = %q, want %q", got, wantAudio)
	}
}

func TestSynthesizeErrors(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		status int
		body   string
	}{
		"non-200 status": {http.StatusBadGateway, "upstream error"},
		"empty body":     {http.StatusOK, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.status)

				_, err := io.WriteString(writer, test.body)
				if err != nil {
					t.Errorf("write: %v", err)
				}
			}))
			t.Cleanup(server.Close)

			client := speech.NewTTS(config.TTS{URL: server.URL, Model: testTTSModel, Voice: "alloy"})

			_, err := client.Synthesize(t.Context(), module.Utterance{Text: "hello"})
			if !errors.Is(err, speech.ErrTTSServer) {
				t.Errorf("err = %v, want ErrTTSServer", err)
			}
		})
	}
}

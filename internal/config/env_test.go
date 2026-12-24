package config_test

import (
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/config"
)

func fromMap(vars map[string]string) *config.Env {
	return config.New(func(key string) (string, bool) {
		raw, ok := vars[key]

		return raw, ok
	})
}

type read struct {
	name string
	get  func(*config.Env) any
	want any
}

func checkReads(t *testing.T, env *config.Env, reads []read) {
	t.Helper()

	for _, r := range reads {
		got := r.get(env)
		if !reflect.DeepEqual(got, r.want) {
			t.Errorf("%s = %#v, want %#v", r.name, got, r.want)
		}
	}

	err := env.Err()
	if err != nil {
		t.Errorf("Err() = %v, want nil", err)
	}
}

func TestUnsetAndEmptyUseDefaults(t *testing.T) {
	t.Parallel()

	defaults := []read{
		{"String", func(e *config.Env) any { return e.String("S", "def") }, "def"},
		{"Int", func(e *config.Env) any { return e.Int("I", 7, 1) }, 7},
		{"Duration", func(e *config.Env) any { return e.Duration("D", time.Minute, 0) }, time.Minute},
		{"Bool", func(e *config.Env) any { return e.Bool("B", true) }, true},
		{"Level", func(e *config.Env) any { return e.Level("L", slog.LevelWarn) }, slog.LevelWarn},
	}

	for name, vars := range map[string]map[string]string{
		"unset": {},
		"empty": {"S": "", "I": "", "D": "", "B": "", "L": ""},
		"blank": {"S": "  ", "I": " ", "D": "\t", "B": " ", "L": " "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkReads(t, fromMap(vars), defaults)
		})
	}
}

func TestValidValues(t *testing.T) {
	t.Parallel()

	env := fromMap(map[string]string{
		"S": " /var/lib/botkit/bot.db ",
		"I": "25",
		"D": "90s",
		"B": "TRUE",
		"L": "debug",
		"C": "Green, red",
	})

	checkReads(t, env, []read{
		{
			"Choices",
			func(e *config.Env) any { return e.Choices("C", nil, []string{"red", "green"}) },
			[]string{"green", "red"},
		},
		{"String", func(e *config.Env) any { return e.String("S", "") }, "/var/lib/botkit/bot.db"},
		{"Int", func(e *config.Env) any { return e.Int("I", 0, 1) }, 25},
		{"Duration", func(e *config.Env) any { return e.Duration("D", 0, time.Second) }, 90 * time.Second},
		{"Bool", func(e *config.Env) any { return e.Bool("B", false) }, true},
		{"Level", func(e *config.Env) any { return e.Level("L", slog.LevelInfo) }, slog.LevelDebug},
	})
}

func TestMalformedValuesAreAllReported(t *testing.T) {
	t.Parallel()

	env := fromMap(map[string]string{
		"COUNT":   "ten",
		"ZERO":    "0",
		"PERIOD":  "5000", // a bare number has no unit
		"SHORT":   "-1s",
		"ENABLED": "yes",
		"LEVEL":   "verbose",
		"CHOICE":  "whatsapp,telegram",

		config.KeyTranscribeURL: "localhost:8080/v1", // no scheme
		config.KeyTTSURL:        "ftp://example.com/v1",
		config.KeyTTSLanguages:  "es,english",
	})

	if got := env.Int("COUNT", 5, 1); got != 5 {
		t.Errorf("Int = %d, want the default", got)
	}

	env.Int("ZERO", 5, 1)
	env.Duration("PERIOD", time.Minute, 0)
	env.Duration("SHORT", time.Minute, 0)
	env.Bool("ENABLED", false)
	env.Level("LEVEL", slog.LevelInfo)
	env.Choices("CHOICE", nil, []string{"whatsapp", "discord"})
	env.Speech()
	env.TTS()

	err := env.Err()
	if err == nil {
		t.Fatal("Err() = nil, want every malformed setting")
	}

	for _, want := range []string{
		`COUNT="ten"`, `ZERO="0": below the minimum 1`, `PERIOD="5000"`,
		`SHORT="-1s": below the minimum 0s`, `ENABLED="yes"`, `LEVEL="verbose"`,
		`CHOICE="whatsapp,telegram": "telegram" is not one of whatsapp, discord`,
		`BOTKIT_TRANSCRIBE_URL="localhost:8080/v1"`,
		`BOTKIT_TTS_URL="ftp://example.com/v1"`,
		`BOTKIT_TTS_LANGUAGES="es,english": not a language code`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Err() does not mention %s:\n%v", want, err)
		}
	}

	if !errors.Is(err, config.ErrBelowMinimum) {
		t.Error("Err() does not wrap ErrBelowMinimum")
	}
}

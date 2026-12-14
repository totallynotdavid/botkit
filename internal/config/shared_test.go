package config_test

import (
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	ana  messaging.Address = "ana"
	luis messaging.Address = "luis"
)

var (
	errNotAUser = errors.New("not a user")
	errNotAChat = errors.New("not a chat")
)

// parseUser stands in for a platform's parser: a user is any text without "@".
func parseUser(raw string) (messaging.Address, error) {
	if strings.Contains(raw, "@") {
		return "", errNotAUser
	}

	return messaging.Address(raw), nil
}

// parseChat stands in for a platform's parser: a chat starts with "#".
func parseChat(raw string) (messaging.Address, error) {
	if !strings.HasPrefix(raw, "#") {
		return "", errNotAChat
	}

	return messaging.Address(raw), nil
}

func TestSharedOverridesEachType(t *testing.T) {
	t.Parallel()

	env := fromMap(map[string]string{
		config.KeyStore:             "/var/lib/bot/state.db",
		config.KeyLogLevel:          "debug",
		config.KeyOwners:            "ana, luis",
		config.KeyAllowOnly:         "rosa",
		config.KeyChats:             "#test, #lab",
		config.KeyRateLimitRequests: "20",
		config.KeyRateLimitPeriod:   "30s",
		config.KeyRateLimitCooldown: "2m",
		config.KeyMaxInFlight:       "3",
		config.KeyOwnMessages:       "true",
	})

	got := env.Shared(config.DefaultShared(), parseUser, parseChat)

	want := config.Shared{
		Store:       "/var/lib/bot/state.db",
		LogLevel:    slog.LevelDebug,
		Owners:      []messaging.Address{ana, luis},
		AllowOnly:   []messaging.Address{"rosa"},
		Chats:       []messaging.Address{"#test", "#lab"},
		RateLimit:   config.RateLimit{Requests: 20, Period: 30 * time.Second, Cooldown: 2 * time.Minute},
		MaxInFlight: 3,
		OwnMessages: true,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Shared() = %#v, want %#v", got, want)
	}

	err := env.Err()
	if err != nil {
		t.Errorf("Err() = %v, want nil", err)
	}
}

func TestSharedKeepsCallerDefaults(t *testing.T) {
	t.Parallel()

	def := config.DefaultShared()
	def.RateLimit.Requests = 60

	got := fromMap(map[string]string{config.KeyMaxInFlight: "2"}).Shared(def, parseUser, parseChat)

	if got.RateLimit.Requests != 60 || got.MaxInFlight != 2 {
		t.Errorf("Shared() requests = %d, in flight = %d, want 60 and 2", got.RateLimit.Requests, got.MaxInFlight)
	}
}

func TestSharedUserListsSkipBlankEntries(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string][]messaging.Address{
		"":               nil,
		" , ,":           nil,
		" ana , luis ":   {ana, luis},
		"ana,,  ,":       {ana},
		"ana\t,\nluis\n": {ana, luis},
	} {
		env := fromMap(map[string]string{config.KeyOwners: raw})

		got := env.Shared(config.DefaultShared(), parseUser, parseChat).Owners
		if !slices.Equal(got, want) || env.Err() != nil {
			t.Errorf("%s=%q: owners = %v, Err() = %v, want %v", config.KeyOwners, raw, got, env.Err(), want)
		}
	}
}

func TestSharedBadValuesNameTheirKey(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		key, value string
		wrapped    error
	}{
		{config.KeyLogLevel, "loud", nil},
		{config.KeyRateLimitRequests, "0", config.ErrBelowMinimum},
		{config.KeyRateLimitPeriod, "soon", nil},
		{config.KeyMaxInFlight, "many", nil},
		{config.KeyOwnMessages, "maybe", nil},
		{config.KeyOwners, "ana,@luis", errNotAUser},
		{config.KeyAllowOnly, "@luis", errNotAUser},
		{config.KeyChats, "#test,luis", errNotAChat},
	} {
		env := fromMap(map[string]string{test.key: test.value})
		env.Shared(config.DefaultShared(), parseUser, parseChat)

		err := env.Err()
		if err == nil || !strings.Contains(err.Error(), test.key+"=") {
			t.Errorf("%s=%q: Err() = %v, want an error naming the key", test.key, test.value, err)

			continue
		}

		if test.wrapped != nil && !errors.Is(err, test.wrapped) {
			t.Errorf("%s=%q: Err() = %v, want it to wrap %v", test.key, test.value, err, test.wrapped)
		}
	}
}

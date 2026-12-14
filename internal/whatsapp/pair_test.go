package whatsapp_test

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/totallynotdavid/botkit/internal/sqlite"
	"github.com/totallynotdavid/botkit/internal/whatsapp"
)

// notTerminal is what stdin and stdout are under systemd or a pipe.
func notTerminal(t *testing.T) *os.File {
	t.Helper()

	file, err := os.Create(filepath.Join(t.TempDir(), "stream"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		closeErr := file.Close()
		if closeErr != nil {
			t.Errorf("close stream: %v", closeErr)
		}
	})

	return file
}

// untouched fails the test if anything created a table in database. Opening a
// whatsapp client creates whatsmeow's tables, so an empty database proves
// Pair stopped before it built a client, let alone dialled.
func untouched(t *testing.T, database *sql.DB) {
	t.Helper()

	var tables int

	err := database.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_master").Scan(&tables)
	if err != nil {
		t.Fatal(err)
	}

	if tables != 0 {
		t.Errorf("Pair created %d tables, want none: it must refuse before opening the store", tables)
	}
}

func TestRegistrationNamesTheDevice(t *testing.T) {
	t.Parallel()

	client := openUnpaired(t, filepath.Join(t.TempDir(), "bot.db"))

	var props waCompanionReg.DeviceProps

	err := proto.Unmarshal(client.Registration().GetDevicePairingData().GetDeviceProps(), &props)
	if err != nil {
		t.Fatal(err)
	}

	if props.GetOs() != "Mac OS" || props.GetPlatformType() != waCompanionReg.DeviceProps_CHROME {
		t.Errorf("device registers as %v on %q, want CHROME on \"Mac OS\"", props.GetPlatformType(), props.GetOs())
	}
}

// pairUpToLogin starts a pairing the phone accepts and returns once it waits for
// the login, with what it prints next and what it returns.
func pairUpToLogin(
	ctx context.Context, t *testing.T, client *whatsapp.Client,
) (lines *bufio.Scanner, returned <-chan error) {
	t.Helper()

	terminal, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		closeErr := terminal.Close()
		if closeErr != nil {
			t.Errorf("close terminal: %v", closeErr)
		}
	})

	result := make(chan error, 1)

	go func() {
		paired := client.PairAccepted(ctx, types.NewJID("51900000000", types.DefaultUserServer), out)

		result <- errors.Join(paired, out.Close())
	}()

	lines = bufio.NewScanner(terminal)
	if !lines.Scan() || lines.Text() != "The phone accepted. Logging in." {
		t.Fatalf("first line = %q, want the wait for the login", lines.Text())
	}

	return lines, result
}

// WhatsApp removes a device that does not log in after the phone accepts it, so
// pairing is not over at the phone's answer.
func TestPairWaitsForTheLogin(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		then func(client *whatsapp.Client, cancel context.CancelFunc)
		want error
	}{
		"the device logs in": {
			then: func(client *whatsapp.Client, _ context.CancelFunc) { client.Dispatch(&events.Connected{}) },
		},
		"WhatsApp refuses the device": {
			then: func(client *whatsapp.Client, _ context.CancelFunc) { client.Dispatch(&events.LoggedOut{}) },
			want: whatsapp.ErrPairFailed,
		},
		"the operator stops waiting": {
			then: func(_ *whatsapp.Client, cancel context.CancelFunc) { cancel() },
			want: context.Canceled,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client := openUnpaired(t, filepath.Join(t.TempDir(), "bot.db"))

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			lines, result := pairUpToLogin(ctx, t, client)

			test.then(client, cancel)

			err := <-result
			if !errors.Is(err, test.want) {
				t.Fatalf("pair() error = %v, want %v", err, test.want)
			}

			confirmed := lines.Scan()
			if confirmed != (test.want == nil) {
				t.Errorf("confirmed = %v, want a confirmation only for a login", confirmed)
			}
		})
	}
}

func TestPairRefusals(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		phone string
		want  error
	}{
		"QR without a terminal":            {want: whatsapp.ErrNotTerminal},
		"pairing code without a terminal":  {phone: "+51900000000", want: whatsapp.ErrNotTerminal},
		"phone without the plus":           {phone: "51900000000", want: whatsapp.ErrInvalidPhone},
		"phone with letters":               {phone: "+5190000abcd", want: whatsapp.ErrInvalidPhone},
		"phone too short to be a number":   {phone: "+519", want: whatsapp.ErrInvalidPhone},
		"phone with separators inside":     {phone: "+51 900 000 000", want: whatsapp.ErrInvalidPhone},
		"phone longer than any E.164 form": {phone: "+1234567890123456", want: whatsapp.ErrInvalidPhone},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			database, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "bot.db"), sqlite.WithoutSync())
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				closeErr := database.Close()
				if closeErr != nil {
					t.Errorf("close database: %v", closeErr)
				}
			})

			err = whatsapp.Pair(t.Context(), database, slog.New(slog.DiscardHandler), whatsapp.PairOptions{
				Phone: test.phone,
				In:    notTerminal(t),
				Out:   notTerminal(t),
			})
			if !errors.Is(err, test.want) {
				t.Fatalf("Pair() error = %v, want %v", err, test.want)
			}

			untouched(t, database)
		})
	}
}

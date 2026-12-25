package sheets_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/sheets"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	open   = "/spreadsheets/d/open-open-open-open-open"
	closed = "/spreadsheets/d/closed-closed-closed-closed"
	budget = "/spreadsheets/closed-closed-closed-closed"
)

// newGoogle answers like Google does. It sends what the bot writes to the
// channel, as "METHOD PATH BODY".
func newGoogle(t *testing.T) (address string, written <-chan string) {
	t.Helper()

	changes := make(chan string, 1)
	mux := http.NewServeMux()

	answer := func(pattern, kind, body string) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, budget) && req.Header.Get("Authorization") != "Bearer short" {
				t.Errorf("%s came without the token", req.URL)
			}

			sent, err := io.ReadAll(req.Body)
			if err != nil {
				t.Error(err)
			}

			if req.Method != http.MethodGet && req.URL.Path != "/token" {
				changes <- req.Method + " " + req.URL.Path + " " + string(sent)
			}

			writer.Header().Set("Content-Type", kind)

			_, err = io.WriteString(writer, body)
			if err != nil {
				t.Error(err)
			}
		})
	}

	answer("GET "+open+"/export", "text/csv", "Cat,Age\n\"Tom, the first\",9\n")
	answer("GET "+closed+"/export", "text/html", "Sign in")
	answer("POST /token", "application/json", `{"access_token": "short", "token_type": "Bearer", "expires_in": 3600}`)
	answer("GET "+budget, "application/json", `{"properties": {"title": "Budget"}, "sheets": [
		{"properties": {"sheetId": 0, "title": "Q4"}}, {"properties": {"sheetId": 7, "title": "Ana's"}}]}`)
	answer("GET "+budget+"/values/{range}", "application/json", `{"range": "'Q4'!A5:B6", "values": [["Food", "10"], ["Rent"]]}`)
	answer("POST "+budget+"/values/{range}", "application/json", `{"updates": {"updatedRange": "'Q4'!A7:B7"}}`)
	answer("PUT "+budget+"/values/{range}", "application/json", `{"updatedRange": "'Q4'!B5"}`)

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL, changes
}

// newAccount writes the key of a Google service account that works at address.
func newAccount(t *testing.T, address string) string {
	t.Helper()

	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}

	account, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "bot@home.test", "token_uri": address + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})),
	})
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "account.json")

	err = os.WriteFile(path, account, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func newRoom(t *testing.T, feature module.New, address string, opts ...botkittest.Option) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "helper", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, feature},
	}, append(opts, botkittest.Setting("SHEETS_PUBLIC_URL", address), botkittest.Setting("SHEETS_API_URL", address))...)
}

func TestAnyChatReadsAPublicSheet(t *testing.T) {
	t.Parallel()

	address, _ := newGoogle(t)
	room := newRoom(t, sheets.New, address)

	for sheet, want := range map[string]string{
		"https://docs.google.com" + open + "/edit?gid=0#gid=0": "\n\n1. Cat | Age\n2. Tom, the first | 9",
		"https://docs.google.com" + closed + "/edit":           "or whoever runs the bot can connect it to this chat.",
		"Budget": "error: This chat has no sheets of its own. Ask for a link to the sheet.",
	} {
		if got := room.Write("ana", `use read_sheet {"sheet": "`+sheet+`"}`).Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q at the end", sheet, got, want)
		}
	}
}

func TestALinkOpensAPrivateSheetForAnyChat(t *testing.T) {
	t.Parallel()

	address, written := newGoogle(t)
	room := newRoom(t, sheets.ByLink, address, botkittest.Setting("GOOGLE_SERVICE_ACCOUNT", newAccount(t, address)))

	const link = "https://docs.google.com" + closed + "/edit#gid=7"

	if got := room.Write("ana", `use read_sheet {"sheet": "`+link+`"}`).Text(); !strings.HasSuffix(got, "5. Food | 10\n6. Rent") {
		t.Errorf("the chat read %q", got)
	}

	changes := `use change_sheet_cells {"sheet": "` + link + `", "range": "Q4!B5", "rows": "12"}`
	if got := room.Write("ana", changes).Text(); got != "Changed 'Q4'!B5." {
		t.Fatalf("without a question, the tool said %q", got)
	}

	if got := <-written; !strings.HasPrefix(got, "PUT "+budget) {
		t.Errorf("wrote %s", got)
	}
}

func TestAConnectedChatReadsAndWritesAPrivateSheet(t *testing.T) {
	t.Parallel()

	address, written := newGoogle(t)
	room := newRoom(t, sheets.New, address, botkittest.Setting("GOOGLE_SERVICE_ACCOUNT", newAccount(t, address)))

	const (
		link = "https://docs.google.com" + closed + "/edit#gid=7"
		adds = `use add_sheet_rows {"sheet": "` + link + `", "rows": "Cat,\"1,5\""}`
	)

	if got := room.Write("ana", adds).Text(); !strings.HasPrefix(got, "error: The bot cannot write in that sheet") {
		t.Errorf("before the sheet is connected, the tool said %q", got)
	}

	form, err := json.Marshal(map[string]any{"Chat": room.Write("ana", adds).Messages[0].To, "Name": "Budget", "Link": link})
	if err != nil {
		t.Fatal(err)
	}

	room.Press("sheets", "Connected sheets", "Connect", "", string(form))

	const shown = "Budget. Tabs: Q4, Ana's.\n'Q4'!A5:B6\n\n5. Food | 10\n6. Rent"
	if got := room.Write("ana", `use read_sheet {"sheet": "budget"}`).Text(); !strings.HasSuffix(got, shown) {
		t.Errorf("the chat read %q, want %q at the end", got, shown)
	}

	room.Write("ana", adds)

	const added = `POST ` + budget + `/values/'Ana''s':append {"values":[["Cat","1,5"]]}`
	if got := <-written; got != added {
		t.Errorf("wrote %s, want %s", got, added)
	}

	question := room.Write("ana", `use change_sheet_cells {"sheet": "Budget", "range": "Q4!B5", "rows": "12"}`).Text()
	if !strings.Contains(question, "write:\n5. 12\n\nover:\n5. Food | 10") {
		t.Errorf("the bot asked %q", question)
	}

	if got := room.Write("ana", "yes").Text(); got != "Changed 'Q4'!B5." {
		t.Errorf("after a yes, the tool said %q", got)
	}

	const changed = `PUT ` + budget + `/values/Q4!B5 {"range":"Q4!B5","values":[["12"]]}`
	if got := <-written; got != changed {
		t.Errorf("wrote %s, want %s", got, changed)
	}
}

package github_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
)

// appOf adds a GitHub App to mux, whose installation has the token "key". It returns
// the path of the key file of the app.
func appOf(t *testing.T, mux *http.ServeMux) string {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	reply := func(pattern, body string) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			if !proves(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), &key.PublicKey) {
				writer.WriteHeader(http.StatusUnauthorized)

				return
			}

			_, err := writer.Write([]byte(body))
			if err != nil {
				t.Error(err)
			}
		})
	}

	reply("GET /app/installations", `[{"id": 5}]`)
	reply("POST /app/installations/5/access_tokens", `{"token": "key", "expires_at": "2100-01-01T00:00:00Z"}`)

	path := filepath.Join(t.TempDir(), "key.pem")
	block := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}

	err = os.WriteFile(path, pem.EncodeToMemory(block), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return path
}

// proves checks a proof as GitHub does: signed by the key, for the app 77, and for
// 10 minutes at the most.
func proves(proof string, key *rsa.PublicKey) bool {
	signed, sealed, _ := strings.Cut(proof, ".")
	written, sealed, _ := strings.Cut(sealed, ".")

	signature, badSignature := base64.RawURLEncoding.DecodeString(sealed)
	claimed, badClaims := base64.RawURLEncoding.DecodeString(written)
	digest := sha256.Sum256([]byte(signed + "." + written))

	var claims struct {
		App   string `json:"iss"`
		Start int64  `json:"iat"`
		End   int64  `json:"exp"`
	}

	now := time.Now().Unix()

	return badSignature == nil && badClaims == nil && json.Unmarshal(claimed, &claims) == nil &&
		rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) == nil &&
		claims.App == "77" && claims.Start < now && claims.End > now && claims.End-claims.Start <= 600
}

func TestAGithubAppOpensAnIssue(t *testing.T) {
	t.Parallel()

	const opens = `use open_github_issue {"title": "Broken", "body": "It fails", "repo": "home/bot"}`

	for app, want := range map[string]string{
		"77": "Opened: https://github.com/home/bot/issues/7",
		"78": "error: GitHub does not accept the GitHub App of the bot.",
	} {
		mux := http.NewServeMux()
		room := newRoomOn(t, mux, botkittest.Setting("GITHUB_REPOS", "home/bot"),
			botkittest.Setting("GITHUB_APP_ID", app), botkittest.Setting("GITHUB_APP_KEY", appOf(t, mux)))

		room.Write("ana", opens)

		if got := room.Write("ana", "yes").Text(); !strings.HasPrefix(got, want) {
			t.Errorf("as the app %s, the tool said %q, want %q", app, got, want)
		}
	}
}

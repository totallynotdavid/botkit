package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const (
	// GitHub takes a proof that lasts up to 10 minutes. It starts a minute ago,
	// because the clock of GitHub may be behind.
	proofLasts  = 8 * time.Minute
	proofBefore = time.Minute

	// spare is how long before its end a token is replaced, so that none ends during
	// a request.
	spare = 5 * time.Minute
)

var (
	errNoID    = errors.New("the GitHub App needs its number")
	errKeyFile = errors.New("the file has no private key that GitHub made")

	errApp       = messaging.Refuse("GitHub does not accept the GitHub App of the bot. The operator has to check its number and its key.")
	errInstalled = messaging.Refuse("The GitHub App of the bot has to be installed on one account, and on no other.")
)

// App is a GitHub App, which acts as itself and not as a person. It works in the
// repositories that the account which installed it gives it.
type App struct {
	address, id string
	key         *rsa.PrivateKey

	mutex sync.Mutex
	pass  pass
}

// pass is what lets the app into the repositories, for an hour.
type pass struct {
	Token string    `json:"token"`
	Ends  time.Time `json:"expires_at"`
}

type installation struct {
	ID      int64   `json:"id"`
	Account Account `json:"account"`
}

// OpenApp reads the private key of the app from keyFile. It does not ask GitHub.
func OpenApp(address, number, keyFile string) (*App, error) {
	if number == "" {
		return nil, errNoID
	}

	written, err := os.ReadFile(keyFile) // #nosec G304 -- the operator names it.
	if err != nil {
		return nil, fmt.Errorf("read the key of the GitHub App: %w", err)
	}

	block, _ := pem.Decode(written)
	if block == nil {
		return nil, errKeyFile
	}

	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.Join(errKeyFile, err)
	}

	return &App{address: address, id: number, key: key}, nil
}

// Client acts as the app.
func (a *App) Client() Client {
	client := New(a.address, "")
	client.app = a

	return client
}

// account is the name that the app writes under.
func (a *App) account(ctx context.Context) (Account, error) {
	var found struct {
		Slug string `json:"slug"`
	}

	err := a.askAsItself(ctx, http.MethodGet, "/app", &found)

	return Account{Login: found.Slug + "[bot]"}, err
}

func (a *App) installation(ctx context.Context) (installation, error) {
	var found []installation

	err := a.askAsItself(ctx, http.MethodGet, "/app/installations", &found)
	if err != nil {
		return installation{}, err
	}

	if len(found) != 1 {
		return installation{}, errInstalled
	}

	return found[0], nil
}

// token returns one that works now.
func (a *App) token(ctx context.Context) (string, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	if time.Now().Before(a.pass.Ends.Add(-spare)) {
		return a.pass.Token, nil
	}

	installed, err := a.installation(ctx)
	if err != nil {
		return "", err
	}

	path := "/app/installations/" + strconv.FormatInt(installed.ID, 10) + "/access_tokens"

	err = a.askAsItself(ctx, http.MethodPost, path, &a.pass)
	if err != nil {
		return "", err
	}

	return a.pass.Token, nil
}

// askAsItself asks what only the holder of the key may know.
func (a *App) askAsItself(ctx context.Context, method, path string, into any) error {
	proof, err := a.proof(time.Now())
	if err != nil {
		return err
	}

	err = New(a.address, proof).ask(ctx, method, path, nil, into)
	if errors.Is(err, errToken) || errors.Is(err, ErrMissing) {
		return errApp
	}

	return err
}

// proof is a JSON Web Token that only the holder of the key can make.
func (a *App) proof(now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"iss": a.id, "iat": now.Add(-proofBefore).Unix(), "exp": now.Add(proofLasts).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("write the proof of the GitHub App: %w", err)
	}

	encoding := base64.RawURLEncoding
	signed := encoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))

	signature, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign the proof of the GitHub App: %w", err)
	}

	return signed + "." + encoding.EncodeToString(signature), nil
}

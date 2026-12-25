package azumi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// changesPerDay is how many changes a new account may make in a day.
	changesPerDay    = 10
	maxChangesPerDay = 100
	changesWindow    = 24 * time.Hour

	// shownOfToken is how many letters of a token tell the operator which one it is.
	shownOfToken = 4
)

var errNoAccount = messaging.Refuse("No GitHub account is connected. The operator connects one on the website of the bot.")

// permissions are what the operator lets the bot do on GitHub. Its fields are those
// of the form.
type permissions struct {
	Open       bool   `label:"Open issues"`
	Comment    bool   `label:"Comment on issues and pull requests"`
	Create     bool   `label:"Create repositories, and choose who sees them"`
	Commit     bool   `label:"Commit files"`
	Publish    bool   `about:"Works for public repositories, unless the account pays for more."          label:"Publish websites"`
	Public     bool   `about:"Without this, every new repository is private."                            label:"Let repositories be public"`
	PerDay     int    `about:"In all chats together. With 0 the bot changes nothing."                    label:"Changes a day"`
	Owner      string `about:"An organization of the account. Empty is the account itself."              label:"New repositories belong to"      optional:"true"`
	OnlyChosen bool   `about:"The chats are in a list below. In any other, the bot does not mention it." label:"Use GitHub in chosen chats only"`
}

// allows reports whether the operator switched action on.
func (p permissions) allows(action string) bool {
	switch action {
	case openIssue:
		return p.Open
	case comment:
		return p.Comment
	case createRepository, changeVisibility:
		return p.Create
	case commitFiles:
		return p.Commit
	case publishSite:
		return p.Publish
	default:
		return false
	}
}

// account is the kept connection with the client that acts as it.
type account struct {
	connection

	client github.Client
	// isApp tells the GitHub App of the settings from a token.
	isApp bool
}

// isClassic reports whether GitHub says what the token may do.
func (a *account) isClassic() bool { return a.scopes != "" }

func (a *account) kind() string {
	switch {
	case a.isApp:
		return "GitHub App"
	case a.isClassic():
		return "Classic, with " + a.scopes
	default:
		return "Fine-grained"
	}
}

// hub is the GitHub account of the bot.
type hub struct {
	store   githubStore
	vault   *module.Vault
	address string
	// app is nil when the settings have none.
	app   *github.App
	shelf shelf
	log   *slog.Logger
}

func newHub(host module.Host, stickers shelf) (hub, error) {
	made := hub{
		store: githubStore{database: host.Database}, vault: host.Vault, shelf: stickers, log: host.Log,
		address: host.Env.String("AZUMI_GITHUB_API_URL", "https://api.github.com"),
	}

	appID, keyFile := host.Env.String("GITHUB_APP_ID", ""), host.Env.String("GITHUB_APP_KEY", "")
	if appID == "" && keyFile == "" {
		return made, nil
	}

	app, err := github.OpenApp(made.address, appID, keyFile)
	if err != nil {
		return hub{}, fmt.Errorf("GITHUB_APP_ID and GITHUB_APP_KEY: %w", err)
	}

	made.app = app

	return made, nil
}

// clientFor uses an App only for the repositories on the list of the operator. It
// may open every private one of an organization, and anyone in a chat can ask.
func (h hub) clientFor(ctx context.Context, own *account, name string) (github.Client, error) {
	if !own.isApp {
		return own.client, nil
	}

	isListed, err := h.store.isListed(ctx, name)
	if err != nil {
		return github.Client{}, err
	}

	if !isListed {
		return github.New(h.address, ""), nil
	}

	return own.client, nil
}

// load opens the account that is kept. It fails with errNoAccount when there is none.
func (h hub) load(ctx context.Context) (*account, error) {
	kept, err := h.store.connection(ctx)
	if err != nil {
		return nil, err
	}

	client, err := h.unseal(kept.sealed)

	return &account{connection: kept, client: client, isApp: kept.sealed == ""}, err
}

// unseal returns the client of what connect kept.
func (h hub) unseal(sealed string) (github.Client, error) {
	if sealed == "" {
		return h.asApp()
	}

	token, err := h.vault.Open(githubFeature, sealed)
	if errors.Is(err, module.ErrSealed) {
		return github.Client{}, messaging.Refuse(
			"The password of the website is another one now, so the operator has to connect GitHub again.")
	}

	if err != nil {
		return github.Client{}, fmt.Errorf("open the GitHub token: %w", err)
	}

	return github.New(h.address, token), nil
}

func (h hub) asApp() (github.Client, error) {
	if h.app == nil {
		return github.Client{}, messaging.Refuse("The settings of the bot have no GitHub App, so it needs a token.")
	}

	return h.app.Client(), nil
}

type connecting struct {
	Token module.Secret `about:"Make one on github.com under Settings, Developer settings. The bot can do at most what it allows. Leave it empty to use the GitHub App of the settings." label:"Token" optional:"true"`
}

// connect keeps the token once GitHub accepts it, or an empty one for the App.
func (h hub) connect(ctx context.Context, visit module.Visit, _ string, asked connecting) (string, error) {
	var sealed, hint string

	if token := strings.TrimSpace(string(asked.Token)); token != "" {
		var err error

		sealed, err = h.vault.Seal(githubFeature, token)
		if err != nil {
			return "", fmt.Errorf("seal the GitHub token: %w", err)
		}

		hint = "…" + token[max(0, len(token)-shownOfToken):]
	}

	client, err := h.unseal(sealed)
	if err != nil {
		return "", err
	}

	own, err := client.Account(ctx)
	if err != nil {
		return "", err
	}

	err = h.store.connect(ctx, connection{
		permissions: permissions{PerDay: changesPerDay},
		sealed:      sealed, hint: hint, login: own.Login, scopes: strings.Join(own.Scopes, ", "), since: visit.Now,
	})
	if err != nil {
		return "", err
	}

	return "Connected as " + own.Login + ".", nil
}

func (h hub) permit(ctx context.Context, _ module.Visit, _ string, asked permissions) (string, error) {
	own, err := h.load(ctx)
	if err != nil {
		return "", err
	}

	if asked.PerDay < 0 || asked.PerDay > maxChangesPerDay {
		return "", messaging.Refuse("The changes a day go from 0 to %d.", maxChangesPerDay)
	}

	asked.Owner, err = own.ownerCalled(ctx, asked.Owner)
	if err != nil {
		return "", err
	}

	return saidSaved, h.store.permit(ctx, asked)
}

// ownerCalled returns the organization called name, or empty for the account itself.
func (a *account) ownerCalled(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, a.login) {
		return "", nil
	}

	names, err := a.client.Organizations(ctx)
	if err != nil {
		return "", err
	}

	index := slices.IndexFunc(names, func(one string) bool { return strings.EqualFold(one, name) })
	if index < 0 {
		return "", messaging.Refuse("%s is not an organization that the token shows. It shows: %s.",
			name, strings.Join(append([]string{a.login}, names...), ", "))
	}

	return names[index], nil
}

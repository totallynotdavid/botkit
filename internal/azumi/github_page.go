package azumi

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const changesShown = 12

func (h hub) page() []module.Section {
	return []module.Section{{
		Title: "Account", About: "The bot acts on GitHub as this account. Give it one of its own.",
		Read:    h.showAccount,
		Actions: []module.Action{{Label: "Connect", Run: module.Submits(h.connect)}},
		RowActions: []module.Action{{
			Label: "Disconnect", Confirm: "Disconnect it? The bot also forgets what it may do on GitHub.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, _ struct{}) (string, error) {
				return "Disconnected.", h.disconnect(ctx)
			}),
		}},
	}, {
		Title: "What it may do",
		About: "Anyone in a chat can ask the bot for what you allow here. It always says on GitHub who asked.",
		Read:  h.showPermissions, Actions: []module.Action{{Label: "Change", Run: module.Submits(h.permit)}},
	}, h.repositorySection(), h.chatSection(), {
		Title: "Last changes", About: "What the bot changed on GitHub, and who asked for it.", Read: h.showChanges,
	}}
}

func (h hub) repositorySection() module.Section {
	return module.Section{
		Title: "Repositories it may change",
		About: "The bot changes no others. One that it creates is added by itself. " +
			"As a GitHub App, it also reads no other private ones, and anyone in a chat can ask about these.",
		Read: h.showRepositories,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, visit module.Visit, _ string, asked struct {
				Repo string `about:"As owner/name, or its link" label:"Repository"`
			},
			) (string, error) {
				name, err := github.NameOf(asked.Repo)
				if err != nil {
					return "", err
				}

				return saidAdded, h.enlist(ctx, name, visit.Now)
			}),
		}},
		RowActions: []module.Action{{
			Label: labelRemove,
			Run: module.Submits(func(ctx context.Context, _ module.Visit, name string, _ struct{}) (string, error) {
				return "Removed. It stays on GitHub.", h.remove(ctx, `DELETE FROM azumi_github_repos WHERE name = ?`, name)
			}),
		}},
	}
}

func (h hub) chatSection() module.Section {
	return module.Section{
		Title: "Chosen chats", About: "They count when you let the bot use GitHub in chosen chats only.",
		Read: h.showChats,
		Actions: []module.Action{{
			Label: labelAdd,
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, asked struct {
				Chat messaging.Address `label:"Chat"`
			},
			) (string, error) {
				_, err := h.database.ExecContext(ctx, `INSERT OR IGNORE INTO azumi_github_chats (chat) VALUES (?)`, asked.Chat)
				if err != nil {
					return "", fmt.Errorf("use GitHub in a chat: %w", err)
				}

				return saidAdded, nil
			}),
		}},
		RowActions: []module.Action{{
			Label: labelRemove,
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, _ struct{}) (string, error) {
				return "Removed.", h.remove(ctx, `DELETE FROM azumi_github_chats WHERE chat = ?`, chat)
			}),
		}},
	}
}

func (h hub) remove(ctx context.Context, query, row string) error {
	_, err := h.database.ExecContext(ctx, query, row)
	if err != nil {
		return fmt.Errorf("take a row off a list of GitHub: %w", err)
	}

	return nil
}

// lacking shows why there is no account to show, unless err is a real failure.
func lacking(err error) (module.Content, error) {
	refusal, isRefusal := errors.AsType[*messaging.RefusalError](err)

	switch {
	case errors.Is(err, errNoAccount):
		return module.Content{Empty: "No account is connected."}, nil
	case isRefusal:
		return module.Content{Empty: refusal.Text}, nil
	default:
		return module.Content{}, err
	}
}

func (h hub) showAccount(ctx context.Context, _ module.Visit) (module.Content, error) {
	own, err := h.load(ctx)
	if err != nil {
		return lacking(err)
	}

	return module.Content{
		Columns: []string{"Account", "Token", "Kind", "Connected"},
		Rows:    []module.Row{{ID: own.login, Cells: []any{own.login, own.hint, own.kind(), own.since}}},
	}, nil
}

func (h hub) showPermissions(ctx context.Context, visit module.Visit) (module.Content, error) {
	own, err := h.load(ctx)
	if err != nil {
		return lacking(err)
	}

	used, err := h.changesSince(ctx, visit.Now.Add(-changesWindow))
	if err != nil {
		return module.Content{}, err
	}

	share := 0.0
	if own.PerDay > 0 {
		share = min(1, float64(used)/float64(own.PerDay))
	}

	content := module.Content{
		Figures: []module.Figure{{
			Label: "Changes in 24 hours", Value: strconv.Itoa(used), Of: strconv.Itoa(own.PerDay), Used: share,
		}},
		Columns: []string{"Setting", columnNow},
		Values: map[string]any{
			"open": own.Open, "comment": own.Comment, "create": own.Create, "commit": own.Commit, "publish": own.Publish,
			"public": own.Public, "perday": own.PerDay, "owner": own.Owner, "onlychosen": own.OnlyChosen,
		},
	}

	for _, one := range []struct{ setting, now string }{
		{"Open issues", allowance(own.Open)},
		{"Comment", allowance(own.Comment)},
		{"Create repositories, and choose who sees them", allowance(own.Create)},
		{"Commit files", allowance(own.Commit)},
		{"Publish websites", allowance(own.Publish)},
		{"Let repositories be public", allowance(own.Public)},
		{"New repositories belong to", cmp.Or(own.Owner, own.login)},
		{"Works in", where(own.OnlyChosen)},
	} {
		content.Rows = append(content.Rows, module.Row{ID: one.setting, Cells: []any{one.setting, one.now}})
	}

	return content, nil
}

func allowance(isAllowed bool) string {
	if isAllowed {
		return "Allowed"
	}

	return "Not allowed"
}

func where(onlyChosen bool) string {
	if onlyChosen {
		return "Chosen chats"
	}

	return "Every chat"
}

func (h hub) showRepositories(ctx context.Context, _ module.Visit) (module.Content, error) {
	own, err := h.load(ctx)
	if err != nil {
		return lacking(err)
	}

	listed, err := h.repositories(ctx)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Repository", "What works", columnAdded}, Empty: "None, so the bot changes only what it creates.",
	}

	if len(listed) == 0 {
		return content, nil
	}

	verdicts := own.verdicts(ctx, listed)

	for index, one := range listed {
		content.Rows = append(content.Rows, module.Row{ID: one.name, Cells: []any{one.name, verdicts[index], one.since}})
	}

	return content, nil
}

// verdicts says of each repository whether the bot can really change it.
func (a *account) verdicts(ctx context.Context, listed []repository) []string {
	granted, err := a.client.Repositories(ctx, github.MaxListed)

	known := make(map[string]*github.Repository, len(granted))
	for index := range granted {
		known[strings.ToLower(granted[index].Name)] = &granted[index]
	}

	// With a full list, one that is not on it may still be granted.
	isWhole := err == nil && len(granted) < github.MaxListed
	verdicts := make([]string, 0, len(listed))

	for _, one := range listed {
		found, isGranted := known[strings.ToLower(one.name)]
		if isGranted {
			verdicts = append(verdicts, a.verdict(found, true))

			continue
		}

		verdicts = append(verdicts, a.lookUp(ctx, one.name, !isWhole))
	}

	return verdicts
}

// lookUp gives the verdict on a repository that is not among those of the account.
func (a *account) lookUp(ctx context.Context, name string, isGranted bool) string {
	found, err := a.client.Repository(ctx, name)

	switch {
	case errors.Is(err, github.ErrMissing):
		return a.verdict(nil, isGranted)
	case err != nil:
		return "GitHub did not say"
	default:
		return a.verdict(&found, isGranted)
	}
}

func (h hub) showChats(ctx context.Context, visit module.Visit) (module.Content, error) {
	chats, err := module.Read(ctx, h.database, func(rows *sql.Rows) (messaging.Address, error) {
		var chat messaging.Address

		err := rows.Scan(&chat)

		return chat, err
	}, `SELECT chat FROM azumi_github_chats ORDER BY chat`)
	if err != nil {
		return module.Content{}, fmt.Errorf("list the chats that use GitHub: %w", err)
	}

	content := module.Content{Columns: []string{columnChat}, Empty: "No chats are chosen."}
	for _, chat := range chats {
		content.Rows = append(content.Rows, module.Row{ID: string(chat), Cells: []any{visit.Chat(ctx, chat)}})
	}

	return content, nil
}

func (h hub) showChanges(ctx context.Context, visit module.Visit) (module.Content, error) {
	changes, err := h.lastChanges(ctx, changesShown)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{columnWhen, "What", "Repository", "Asked by", columnChat, "Detail"}, Empty: nothingYet,
	}

	for index := range changes {
		one := &changes[index]

		chat := ""
		if one.chat != "" {
			chat = visit.Chat(ctx, one.chat)
		}

		content.Rows = append(content.Rows, module.Row{
			ID: strconv.FormatInt(one.id, 10), Cells: []any{one.at, one.action, one.repo, one.who, chat, one.detail},
		})
	}

	return content, nil
}

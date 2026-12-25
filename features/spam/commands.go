package spam

import (
	"context"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	actionParam = "action"
	wordParam   = "word"
	// A sample shorter than this would ban common words such as "hello".
	shortestSample = 10
)

func (f *filter) commands() []module.Command {
	return []module.Command{
		{
			Name:        name,
			Description: "Remove the message you reply to, and its author",
			Usage:       name,
			Does:        []messaging.Action{messaging.DeleteMessages, messaging.BanMember, messaging.KickMember},
			Run:         f.report,
		},
		{
			Name:        "blockword",
			Description: "Choose words that no member may write",
			Usage:       "blockword <add|remove|list> [words]",
			Examples:    []string{"blockword add free crypto", "blockword list"},
			Params: []messaging.Param{
				{Name: actionParam, Description: "add, remove or list", Required: true},
				{Name: wordParam, Description: "A word or a phrase"},
			},
			Run: f.blockword,
		},
	}
}

// report removes the message that req replies to and bans its author.
func (f *filter) report(ctx context.Context, req module.Request) error {
	quoted := req.Message.Quoted
	if quoted == nil || quoted.FromBot || quoted.User == "" {
		return messaging.Refuse("Reply to the spam with %s%s.", req.Prefix, name)
	}

	err := authorize(ctx, req, quoted.User)
	if err != nil {
		return err
	}

	err = req.Chat.DeleteQuoted(ctx)
	if err != nil {
		return fmt.Errorf("remove spam: %w", err)
	}

	community := req.Message.Community
	sample := normalize(quoted.Text)

	if len(sample) >= shortestSample {
		err = f.store.addSample(ctx, community, sample)
		if err != nil {
			return err
		}
	}

	err = f.store.record(ctx, removal{
		community: community, user: quoted.User, name: known(ctx, req, quoted.User), reason: "marked by an admin",
		text: quoted.Text, at: req.Message.Time,
	})
	if err != nil {
		return err
	}

	return expel(ctx, req.Server, community, quoted.User, "marked by an admin")
}

// known is what people call user. A quote carries no name, and one who already
// left has only the address.
func known(ctx context.Context, req module.Request, user messaging.Address) string {
	member, err := req.Member(ctx, string(user))
	if err != nil {
		return string(user)
	}

	return member.Name
}

// authorize refuses unless the author of req may delete the messages of target
// and remove them.
func authorize(ctx context.Context, req module.Request, target messaging.Address) error {
	err := req.Authorize(ctx, messaging.DeleteMessages, "")
	if err != nil {
		return err
	}

	action := messaging.KickMember
	if _, ok := req.Server.(messaging.Bans); ok {
		action = messaging.BanMember
	}

	return req.Authorize(ctx, action, target)
}

func (f *filter) blockword(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	action, rest := module.CutWord(strings.TrimSpace(req.Args))
	word := plain(rest)
	community := req.Message.Community

	switch {
	case action == "list":
		return f.list(ctx, req)
	case action == "add" && word != "":
		return f.store.addWord(ctx, community, word)
	case action == "remove" && word != "":
		removed, err := f.store.removeWord(ctx, community, word)
		if err == nil && !removed {
			return messaging.Refuse("%q is not blocked.", word)
		}

		return err
	default:
		return req.Incomplete()
	}
}

func (f *filter) list(ctx context.Context, req module.Request) error {
	words, err := f.store.words(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	if len(words) == 0 {
		return req.Reply(ctx, "No word is blocked.")
	}

	return req.Reply(ctx, "Blocked: %s", strings.Join(words, ", "))
}

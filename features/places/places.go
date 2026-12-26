// Package places makes and arranges the chats of a community from the chat. It
// makes a group, a channel or a place for announcements in it, a whole community,
// or a public channel that belongs to none, and deletes what it made. It lists
// the chats, gets links to them, and moves a group into the community or out of
// it.
package places

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "places"

	group         = "group"
	channel       = "channel"
	announcements = "announcements"
	community     = "community"

	add    = "add"
	remove = "remove"

	// maxName is the longest name Discord takes. WhatsApp refuses a shorter one
	// itself.
	maxName = 100
)

type places struct {
	log       *slog.Logger
	isOwner   func(ctx context.Context, user messaging.Address) (bool, error)
	store     *store
	deletions deletions
}

// New sets the feature up.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &places{
		log: host.Log, isOwner: host.IsOwner, store: store,
		deletions: deletions{waiting: map[asker]deletion{}},
	}

	return module.Module{
		Name:     moduleName,
		About:    "Makes groups, channels and communities.",
		OnMove:   follow,
		OnDelete: forget,
		Commands: []module.Command{{
			Name:        "create",
			Description: "Makes a group, a channel, a place for announcements or a community",
			Place:       module.InBoth,
			Usage:       "create <group | channel | announcements | community> <name>",
			Examples: []string{
				"create group Book club", "create channel News", "create announcements Club news",
				"create community Chess fans",
			},
			Params: []messaging.Param{
				{
					Name: "kind", Description: "What to make",
					Choices: []string{group, channel, announcements, community},
				},
				{Name: "name", Description: "Its name"},
			},
			Does: []messaging.Action{messaging.ArrangeChats},
			Run:  feature.create,
		}, {
			Name:        "delete",
			Description: "Deletes a place that I made",
			Place:       module.InBoth,
			Usage:       "delete <place> | delete confirm",
			Examples:    []string{"delete Book club", "delete confirm"},
			Params:      []messaging.Param{{Name: "place", Description: "Its name, or confirm"}},
			Does:        []messaging.Action{messaging.ArrangeChats},
			Run:         feature.discard,
		}, {
			Name:        moduleName,
			Description: "Lists the groups or channels here, or adds or removes a group",
			Usage:       "places [add <group> | remove <group>]",
			Examples:    []string{moduleName, "places add Book club", "places remove Book club"},
			Params: []messaging.Param{
				{Name: "change", Description: "What to do with a group", Choices: []string{add, remove}},
				{Name: "group", Description: "Its name"},
			},
			Does: []messaging.Action{messaging.ArrangeChats},
			Run:  feature.arrange,
		}, {
			Name:        "invite",
			Description: "Gets a link to this community or to one of its places",
			Usage:       "invite [place]",
			Examples:    []string{"invite", "invite here", "invite announcements"},
			Params: []messaging.Param{
				{Name: "place", Description: "Where the link leads", Kind: messaging.Channel},
			},
			Does: []messaging.Action{messaging.InvitePeople},
			Run:  feature.invite,
		}},
	}, nil
}

func (p *places) create(ctx context.Context, req module.Request) error {
	kind, rest := module.CutWord(req.Args)

	name := strings.Join(strings.Fields(rest), " ")
	if name == "" {
		return req.Incomplete()
	}

	if utf8.RuneCountInString(name) > maxName {
		return messaging.Refuse("That name is too long. Keep it under %d characters.", maxName)
	}

	switch strings.ToLower(kind) {
	case group:
		return p.createChat(ctx, req, group, messaging.ChatSpec{Name: name})
	case channel:
		return p.createChannel(ctx, req, name)
	case announcements:
		return p.createChat(ctx, req, "place for announcements", messaging.ChatSpec{Name: name, Announcements: true})
	case community:
		return p.createCommunity(ctx, req, name)
	default:
		return req.Incomplete()
	}
}

func (p *places) createCommunity(ctx context.Context, req module.Request, name string) error {
	founder, founds := req.Founder()
	if !founds {
		return messaging.Refuse("I can't make a community on this service. Make it yourself, then add me to it.")
	}

	return p.found(ctx, req, community, func() (messaging.NewPlace, error) {
		return founder.CreateCommunity(ctx, req.Message.User, name)
	})
}

// createChannel makes a channel of the community where the service has those,
// as on Discord, and a public one elsewhere.
func (p *places) createChannel(ctx context.Context, req module.Request, name string) error {
	founder, founds := req.Founder()
	if !founds {
		return p.createChat(ctx, req, channel, messaging.ChatSpec{Name: name})
	}

	return p.found(ctx, req, channel, func() (messaging.NewPlace, error) {
		return founder.CreateBroadcast(ctx, name)
	})
}

// found makes a place that belongs to the bot's own account, which only the
// people who run the bot may ask for.
func (p *places) found(
	ctx context.Context, req module.Request, kind string, start func() (messaging.NewPlace, error),
) error {
	owner, err := p.isOwner(ctx, req.Message.User)
	if err != nil {
		return fmt.Errorf("check who runs the bot: %w", err)
	}

	if !owner {
		return messaging.Deny("Only the people who run this bot can do that: it would belong to the bot's own account.")
	}

	place, err := start()

	return p.report(ctx, req, madePlace{kind: kind}, place, err)
}

// createChat makes a chat in the community of the request.
func (p *places) createChat(ctx context.Context, req module.Request, kind string, spec messaging.ChatSpec) error {
	if req.Server == nil {
		return messaging.Refuse("Write me that in the community where the %s should be.", kind)
	}

	err := req.Authorize(ctx, messaging.ArrangeChats, "")
	if err != nil {
		return err
	}

	maker, err := req.ChatMaker()
	if err != nil {
		return err
	}

	place, err := maker.CreateChat(ctx, req.Message.Community, req.Message.User, spec)

	return p.report(ctx, req, madePlace{kind: kind, community: req.Message.Community}, place, err)
}

func (p *places) report(
	ctx context.Context, req module.Request, made madePlace, place messaging.NewPlace, err error,
) error {
	if err != nil {
		return fmt.Errorf("make a %s: %w", made.kind, err)
	}

	p.log.InfoContext(ctx, "place_created", "kind", made.kind, "place", place.Address, "by", req.Message.User)

	made.address, made.name = place.Address, place.Name

	// The place exists, so its link is worth more to the person than this error.
	err = p.store.add(ctx, made)
	if err != nil {
		p.log.ErrorContext(ctx, "place_not_remembered", "place", place.Address, "error", err)
	}

	text := fmt.Sprintf("I made the %s %s.", made.kind, place.Mention)
	if place.Link != "" {
		text += " Enter with this link: " + place.Link
	}

	if place.Pending {
		text += "\nI could not make you an admin yet. Enter with the link and I will."
	}

	return req.Reply(ctx, "%s", text)
}

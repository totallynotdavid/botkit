package places

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/module"
)

const (
	confirmation = "confirm"
	// confirmIn is how long a deletion waits for its confirmation.
	confirmIn = 5 * time.Minute
)

// asker is who asked for a deletion, and where. Only the same person confirms
// it, in the same chat.
type asker struct{ user, chat bot.Address }

type deletion struct {
	place   bot.Address
	expires time.Time
}

// deletions are those that wait for a confirmation. A restart drops them, and
// then the person asks again.
type deletions struct {
	mu      sync.Mutex
	waiting map[asker]deletion
}

func (d *deletions) ask(who asker, place bot.Address, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()

	for one, other := range d.waiting {
		if now.After(other.expires) {
			delete(d.waiting, one)
		}
	}

	d.waiting[who] = deletion{place: place, expires: now.Add(confirmIn)}
}

// confirm returns the place that who asked to delete, once.
func (d *deletions) confirm(who asker, now time.Time) (bot.Address, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	asked, found := d.waiting[who]
	delete(d.waiting, who)

	return asked.place, found && !now.After(asked.expires)
}

// discard asks for a confirmation first, because no service brings a deleted
// place back.
func (p *places) discard(ctx context.Context, req module.Request) error {
	ref := strings.Join(strings.Fields(req.Args), " ")
	if ref == "" {
		return req.Incomplete()
	}

	made, err := p.deletable(ctx, req)
	if err != nil {
		return err
	}

	who := asker{user: req.Message.User, chat: req.Message.Chat}

	if strings.EqualFold(ref, confirmation) {
		address, waits := p.deletions.confirm(who, req.Message.Time)

		at := slices.IndexFunc(made, func(one madePlace) bool { return one.address == address })
		if !waits || at < 0 {
			return bot.Refuse("There is nothing to confirm. Write `%sdelete` with the name of the place first.", req.Prefix)
		}

		return p.carryOut(ctx, req, made[at])
	}

	place, err := find(ctx, req, made, ref)
	if err != nil {
		return err
	}

	if place.address == req.Message.Chat || place.address == req.Message.Community {
		return bot.Refuse("Write me that in another place: this one goes away.")
	}

	p.deletions.ask(who, place.address, req.Message.Time)

	return req.Reply(ctx, "%s This cannot be undone. Write `%sdelete %s` within %d minutes to go on.",
		place.loss(), req.Prefix, confirmation, int(confirmIn.Minutes()))
}

// deletable returns the places that the author of the request may delete. Those
// that belong to the bot's own account are for the people who run the bot.
func (p *places) deletable(ctx context.Context, req module.Request) ([]madePlace, error) {
	owner, err := p.isOwner(ctx, req.Message.User)
	if err != nil {
		return nil, fmt.Errorf("check who runs the bot: %w", err)
	}

	var denied error
	if req.Server != nil {
		denied = req.Authorize(ctx, bot.ArrangeChats, "")
	}

	if denied != nil && !owner {
		return nil, denied
	}

	made, err := p.store.within(ctx, req.Message.Community)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(made, func(one madePlace) bool {
		if one.community == "" {
			return !owner
		}

		return denied != nil
	}), nil
}

// find returns the one place in made that ref names: by its address, its name,
// or in any way the service names a chat of the community.
func find(ctx context.Context, req module.Request, made []madePlace, ref string) (madePlace, error) {
	mentioned, err := mention(ctx, req, ref)
	if err != nil {
		return madePlace{}, err
	}

	var found []madePlace

	for _, one := range made {
		if string(one.address) == ref {
			return one, nil
		}

		if strings.EqualFold(one.name, ref) || one.address == mentioned {
			found = append(found, one)
		}
	}

	switch len(found) {
	case 0:
		return madePlace{}, bot.Refuse("I only delete places I made, and I made none here called %s.", ref)
	case 1:
		return found[0], nil
	}

	var options strings.Builder
	for _, one := range found {
		fmt.Fprintf(&options, "\n%s: %s", one.kind, one.address)
	}

	return madePlace{}, bot.Refuse("I made several places called %s. Write one of these instead of the name:%s",
		ref, options.String())
}

// mention returns the chat of the community that ref names, or "" when it names
// none.
func mention(ctx context.Context, req module.Request, ref string) (bot.Address, error) {
	if req.Server == nil {
		return "", nil
	}

	chat, err := req.Channel(ctx, ref)
	if _, unknown := errors.AsType[*bot.RefusalError](err); unknown {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("find the place to delete: %w", err)
	}

	return chat.Address, nil
}

// loss says what people lose with the place.
func (m madePlace) loss() string {
	if m.kind == community {
		return fmt.Sprintf("This ends the community %s for everyone. Its announcements go away and its groups stay, "+
			"each on its own.", m.name)
	}

	return fmt.Sprintf("This deletes the %s %s for everyone.", m.kind, m.name)
}

// erase deletes place on its service.
func erase(ctx context.Context, req module.Request, place madePlace) error {
	service, err := req.Chat.CommunityOf(cmp.Or(place.community, place.address))
	if err != nil {
		return fmt.Errorf("reach the %s: %w", place.kind, err)
	}

	maker, makes := service.(bot.ChatMaker)
	founder, founds := service.(bot.Founder)

	switch {
	case place.community != "" && makes:
		err = maker.DeleteChat(ctx, place.community, place.address)
	case place.kind == community && founds:
		err = founder.DeleteCommunity(ctx, place.address)
	case place.community == "" && founds:
		err = founder.DeleteBroadcast(ctx, place.address)
	default:
		err = bot.Refuse("I can't delete that %s from here.", place.kind)
	}

	if err != nil {
		return fmt.Errorf("delete the %s: %w", place.kind, err)
	}

	return nil
}

// ends returns the places that are gone once place is deleted. A community takes
// its announcements with it.
func ends(ctx context.Context, req module.Request, place madePlace) ([]bot.Address, error) {
	if place.kind != community {
		return []bot.Address{place.address}, nil
	}

	service, err := req.Chat.CommunityOf(place.address)
	if err != nil {
		return nil, fmt.Errorf("reach the %s: %w", place.kind, err)
	}

	news, err := service.FindAnnouncements(ctx, place.address)
	if err != nil {
		return nil, fmt.Errorf("find its announcements: %w", err)
	}

	return []bot.Address{place.address, news.Address}, nil
}

func (p *places) carryOut(ctx context.Context, req module.Request, place madePlace) error {
	// The service no longer tells what a deleted community had.
	gone, err := ends(ctx, req, place)
	if err != nil {
		return err
	}

	err = erase(ctx, req, place)
	if err != nil {
		return err
	}

	p.log.InfoContext(ctx, "place_deleted", "kind", place.kind, "place", place.address, "by", req.Message.User)

	for _, address := range gone {
		err = req.Forget(ctx, address)
		if err != nil {
			return fmt.Errorf("forget the deleted place: %w", err)
		}
	}

	err = p.store.forget(ctx, place.address)
	if err != nil {
		return err
	}

	return req.Reply(ctx, "I deleted the %s %s.", place.kind, place.name)
}

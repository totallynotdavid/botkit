package whatsapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"

	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// deleteChannelQuery is the id of the query that WhatsApp Web deletes a
	// channel with.
	deleteChannelQuery = "30062808666639665"
	stateDeleted       = "deleted"
)

var errChannelKept = errors.New("WhatsApp did not delete the channel")

// DeleteChat closes a group. WhatsApp cannot delete one for everybody, so the
// bot removes the members and leaves. It leaves last, because it can finish an
// interrupted deletion only while it is an admin.
func (c *Client) DeleteChat(ctx context.Context, _, chat messaging.Address) error {
	jid, err := parseJID(chat)
	if err != nil {
		return err
	}

	info, err := c.groups.GetGroupInfo(ctx, jid)
	if isLeft(err) {
		return c.forgetGroup(ctx, jid)
	}

	if err != nil {
		return readError("group", jid, err)
	}

	err = c.empty(ctx, info)
	if err != nil {
		return err
	}

	if !info.LinkedParentJID.IsEmpty() {
		err = c.UnlinkChat(ctx, address(info.LinkedParentJID), chat)
		if err != nil {
			return err
		}
	}

	err = c.groups.LeaveGroup(ctx, jid)
	if err != nil {
		return fmt.Errorf("leave group %s: %w", jid, err)
	}

	return c.forgetGroup(ctx, jid)
}

// DeleteCommunity closes a community. WhatsApp closes its announcement group
// and its General group with it, and keeps the other groups, each on its own.
func (c *Client) DeleteCommunity(ctx context.Context, community messaging.Address) ([]messaging.Address, error) {
	jid, err := parseJID(community)
	if err != nil {
		return nil, err
	}

	// The groups stop naming their community once it is deleted.
	linked, err := c.linkedGroups(ctx, jid)
	if err != nil {
		return nil, err
	}

	err = c.groups.DeleteCommunity(ctx, jid)
	if err != nil && !isGone(err) {
		return nil, changeError("delete community", err)
	}

	return c.closed(ctx, linked), c.forgetGroup(ctx, jid)
}

func (c *Client) linkedGroups(ctx context.Context, community types.JID) ([]*types.GroupInfo, error) {
	joined, err := c.groups.GetJoinedGroups(ctx)
	if err != nil {
		return nil, readError("community", community, err)
	}

	var linked []*types.GroupInfo

	for _, group := range joined {
		if group.LinkedParentJID == community {
			linked = append(linked, group)
		}
	}

	return linked, nil
}

// closed returns those of a deleted community's groups that no longer exist.
// WhatsApp does not mark which one is General, so it is asked about each.
func (c *Client) closed(ctx context.Context, linked []*types.GroupInfo) []messaging.Address {
	var closed []messaging.Address

	for _, group := range linked {
		if !group.IsDefaultSubGroup {
			_, err := c.groups.GetGroupInfo(ctx, group.JID)
			if !isLeft(err) {
				if err != nil {
					c.log.WarnContext(ctx, "read a group of a deleted community", "group", group.JID, "error", err)
				}

				continue
			}
		}

		closed = append(closed, address(group.JID))
	}

	return closed
}

// isLeft reports whether err says that the account has no such group.
func isLeft(err error) bool {
	return errors.Is(err, whatsmeow.ErrNotInGroup) || errors.Is(err, whatsmeow.ErrGroupNotFound)
}

// DeleteBroadcast deletes a WhatsApp channel for everyone who follows it.
func (c *Client) DeleteBroadcast(ctx context.Context, channel messaging.Address) error {
	jid, err := parseJID(channel)
	if err != nil {
		return err
	}

	info, err := c.newsletters.GetNewsletterInfo(ctx, jid)
	if isGone(err) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("read channel %s: %w", jid, err)
	}

	if info.State.Type != stateDeleted {
		err = c.newsletters.DeleteNewsletter(ctx, jid)
		if err != nil {
			return changeError("delete channel", err)
		}
	}

	return c.made.forgetChannel(ctx, info.ThreadMeta.InviteCode)
}

// empty removes everyone but the bot from group.
func (c *Client) empty(ctx context.Context, group *types.GroupInfo) error {
	var others []types.JID

	for i := range group.Participants {
		member := &group.Participants[i]
		if !c.isOwn(member.JID) && !c.isOwn(member.PhoneNumber) && !c.isOwn(member.LID) {
			others = append(others, member.JID)
		}
	}

	if len(others) == 0 {
		return nil
	}

	removed, err := c.groups.UpdateGroupParticipants(ctx, group.JID, others, whatsmeow.ParticipantChangeRemove)
	if err != nil {
		return changeError("empty group", err)
	}

	for i := range removed {
		// Not found is someone who left in the meantime.
		if code := removed[i].Error; code != 0 && code != http.StatusNotFound {
			return messaging.Refuse("WhatsApp didn't let me remove everyone from %s, so it is still there. "+
				"I need to be an admin of it.", group.Name)
		}
	}

	return nil
}

func (c *Client) forgetGroup(ctx context.Context, group types.JID) error {
	c.places.outdate()
	c.roster.forget()

	return c.made.forgetPromises(ctx, group)
}

// changeError turns the refusal of a change into one the user reads.
func changeError(action string, err error) error {
	if errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotAuthorized) {
		return messaging.Deny("WhatsApp didn't let me do that. I need to be an admin there.")
	}

	return fmt.Errorf("%s: %w", action, err)
}

// isGone reports whether err says that a place does not exist. Queries about
// channels answer with GraphQL errors, which carry the same codes.
func isGone(err error) bool {
	if errors.Is(err, whatsmeow.ErrIQNotFound) || errors.Is(err, whatsmeow.ErrIQGone) {
		return true
	}

	var query types.GraphQLError

	return errors.As(err, &query) &&
		(query.Extensions.ErrorCode == http.StatusNotFound || query.Extensions.ErrorCode == http.StatusGone)
}

func (s server) DeleteCommunity(ctx context.Context, community types.JID) error {
	//nolint:staticcheck // whatsmeow has no method for it.
	_, err := s.DangerousInternals().SendGroupIQ(ctx, "set", community, waBinary.Node{Tag: "delete_parent"})
	if err != nil {
		return fmt.Errorf("delete parent group: %w", err)
	}

	return nil
}

func (s server) DeleteNewsletter(ctx context.Context, channel types.JID) error {
	//nolint:staticcheck // whatsmeow has no method for it.
	answer, err := s.DangerousInternals().SendMexIQ(ctx, deleteChannelQuery, map[string]any{"newsletter_id": channel})
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}

	var deleted map[string]struct {
		State types.WrappedNewsletterState `json:"state"`
	}

	err = json.Unmarshal(answer, &deleted)
	if err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}

	if state := deleted["xwa2_newsletter_delete_v2"].State.Type; state != stateDeleted {
		return fmt.Errorf("%w: it is %q", errChannelKept, state)
	}

	return nil
}

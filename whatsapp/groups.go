package whatsapp

import (
	"context"
	"fmt"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// groups is the part of WhatsApp that reads and changes groups. A community is
// a group too: the parent its groups are linked to, where nobody writes.
type groups interface {
	communities

	GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error)
	GetGroupInfo(ctx context.Context, group types.JID) (*types.GroupInfo, error)
	CreateGroup(ctx context.Context, request whatsmeow.ReqCreateGroup) (*types.GroupInfo, error)
	// GetGroupInviteLink returns the link that lets people in, a new one if reset.
	GetGroupInviteLink(ctx context.Context, group types.JID, reset bool) (string, error)
	UpdateGroupParticipants(
		ctx context.Context, group types.JID, members []types.JID, change whatsmeow.ParticipantChange,
	) ([]types.GroupParticipant, error)
	// LeaveGroup takes the bot's own account out of group.
	LeaveGroup(ctx context.Context, group types.JID) error
}

// communities is what WhatsApp does only to a community.
type communities interface {
	// CreateCommunity also makes the community's announcement group and its
	// General group.
	CreateCommunity(ctx context.Context, name string) (*types.GroupInfo, error)
	// DeleteCommunity also deletes the community's announcement group.
	DeleteCommunity(ctx context.Context, community types.JID) error
	// GetLinkedGroupsParticipants returns the members of every group of community.
	GetLinkedGroupsParticipants(ctx context.Context, community types.JID) ([]types.JID, error)
	LinkGroup(ctx context.Context, community, group types.JID) error
	UnlinkGroup(ctx context.Context, community, group types.JID) error
	// RemoveFromCommunity removes member from community and each of its groups. It
	// returns the error code WhatsApp gave, or 0.
	RemoveFromCommunity(ctx context.Context, community, member types.JID) (int, error)
}

// server adds to whatsmeow what it has no working method for.
type server struct{ *whatsmeow.Client }

// CreateCommunity exists because whatsmeow's CreateGroup also sends the settings
// of a plain group, and WhatsApp refuses those for a community:
// https://github.com/tulir/whatsmeow/issues/1378
func (s server) CreateCommunity(ctx context.Context, name string) (*types.GroupInfo, error) {
	const group = "group"

	//nolint:staticcheck // CreateGroup cannot leave those settings out.
	internals := s.DangerousInternals()

	answer, err := internals.SendGroupIQ(ctx, "set", types.GroupServerJID, waBinary.Node{
		Tag:   "create",
		Attrs: waBinary.Attrs{"subject": name},
		Content: []waBinary.Node{
			{Tag: "parent", Attrs: waBinary.Attrs{"default_membership_approval_mode": "request_required"}},
			{Tag: "create_general_chat"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create community: %w", err)
	}

	created, ok := answer.GetOptionalChildByTag(group)
	if !ok {
		return nil, &whatsmeow.ElementMissingError{Tag: group, In: "response to community creation"}
	}

	community, err := internals.ParseGroupNode(&created)
	if err != nil {
		return nil, fmt.Errorf("read the new community: %w", err)
	}

	return community, nil
}

func (s server) RemoveFromCommunity(ctx context.Context, community, member types.JID) (int, error) {
	const remove = "remove"

	//nolint:staticcheck // UpdateGroupParticipants cannot set linked_groups.
	answer, err := s.DangerousInternals().SendGroupIQ(ctx, "set", community, waBinary.Node{
		Tag:     remove,
		Attrs:   waBinary.Attrs{"linked_groups": "true"},
		Content: []waBinary.Node{{Tag: "participant", Attrs: waBinary.Attrs{"jid": member}}},
	})
	if err != nil {
		return 0, fmt.Errorf("remove from community: %w", err)
	}

	removed, ok := answer.GetOptionalChildByTag(remove, "participant")
	if !ok {
		return 0, &whatsmeow.ElementMissingError{Tag: "participant", In: "response to community removal"}
	}

	return removed.AttrGetter().OptionalInt("error"), nil
}

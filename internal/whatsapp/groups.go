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
	GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error)
	GetGroupInfo(ctx context.Context, group types.JID) (*types.GroupInfo, error)
	// GetLinkedGroupsParticipants returns the members of every group of community.
	GetLinkedGroupsParticipants(ctx context.Context, community types.JID) ([]types.JID, error)
	CreateGroup(ctx context.Context, request whatsmeow.ReqCreateGroup) (*types.GroupInfo, error)
	// GetGroupInviteLink returns the link that lets people in, a new one if reset.
	GetGroupInviteLink(ctx context.Context, group types.JID, reset bool) (string, error)
	LinkGroup(ctx context.Context, community, group types.JID) error
	UnlinkGroup(ctx context.Context, community, group types.JID) error
	UpdateGroupParticipants(
		ctx context.Context, group types.JID, members []types.JID, change whatsmeow.ParticipantChange,
	) ([]types.GroupParticipant, error)
	// RemoveFromCommunity removes member from community and each of its groups. It
	// returns the error code WhatsApp gave, or 0.
	RemoveFromCommunity(ctx context.Context, community, member types.JID) (int, error)
}

// server adds to whatsmeow what it has no method for.
type server struct{ *whatsmeow.Client }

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

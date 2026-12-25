package discord

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/messaging"
)

// TakeDuties keeps what the next Connect asks permissions for.
func (c *Client) TakeDuties(duties messaging.Duties) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.duties = duties
}

// permissionsFor returns what the bot needs in a server for its duties. A bot
// that works only in direct messages needs nothing.
func permissionsFor(duties messaging.Duties) []rule {
	if !duties.InCommunities {
		return nil
	}

	needed := everyday()

	for _, action := range duties.Does {
		needs, known := ruleOf(action)
		if known && !slices.ContainsFunc(needed, needs.same) {
			needed = append(needed, needs)
		}
	}

	return needed
}

// everyday are the permissions to read a channel and to answer in it with text,
// an image or a reaction, which any bot may do.
func everyday() []rule {
	return []rule{
		viewChannel(), sendMessages(),
		{permission: api.PermissionSendMessagesInThreads, name: "Send Messages in Threads"},
		{permission: api.PermissionAttachFiles, name: "Attach Files"},
		{permission: api.PermissionAddReactions, name: "Add Reactions"},
		// Discord asks for it when the bot reacts.
		{permission: api.PermissionReadMessageHistory, name: "Read Message History"},
	}
}

func (r rule) same(other rule) bool { return r.permission == other.permission }

// addLink is where a person adds the bot to a server with the needed
// permissions. For a server it is already in, the same page gives it the ones it
// lacks, and server selects that one. 0 lets the person choose.
func addLink(application, server snowflake.ID, needed []rule) string {
	var permissions api.Permissions
	for _, needs := range needed {
		permissions = permissions.Add(needs.permission)
	}

	values := api.QueryValues{
		"client_id": application, "scope": "bot applications.commands", "permissions": int64(permissions),
	}
	if server != 0 {
		values["guild_id"] = server
		values["disable_guild_select"] = true
	}

	return api.AuthorizeURL(values)
}

// checkPermissions warns the operator about a server that gives the bot too
// little. The bot still runs there, and refuses what it cannot do.
func (s *session) checkPermissions(server guild, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), menuTimeout)
	defer cancel()

	self, err := server.member(ctx, address(server.client.ID()))
	if err != nil {
		log.Warn("could not read the bot's permissions in a server",
			slog.String("server", server.Name), slog.Any("error", err))

		return
	}

	var missing []string

	for _, needs := range s.needed {
		if !server.allows(self, needs) {
			missing = append(missing, needs.name)
		}
	}

	if len(missing) == 0 {
		return
	}

	log.Warn("the bot lacks permissions in a server; open the link to give them",
		slog.String("server", server.Name), slog.String("missing", strings.Join(missing, ", ")),
		slog.String("link", addLink(server.client.ApplicationID, server.ID, s.needed)))
}

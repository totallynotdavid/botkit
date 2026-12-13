package community

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/totallynotdavid/botkit/internal/bot"
)

func (a *App) rolesCommand() *serverCommand {
	const name = "roles"

	return a.command(name, "Show the roles you can pick, or change the list",
		"roles [add <@role> | remove <@role>]",
		[]string{"roles", "roles add @Gamers", "roles remove @Gamers"},
		func(ctx context.Context, req request) error {
			verb, ref := cutWord(req.args)

			switch {
			case verb == "":
				return a.listRoles(ctx, req)
			case verb == "add" && ref != "":
				return a.offerRole(ctx, req, ref)
			case verb == "remove" && ref != "":
				return a.withdrawRole(ctx, req, ref)
			default:
				return a.usage(name)
			}
		})
}

func (a *App) listRoles(ctx context.Context, req request) error {
	roles, err := a.store.selfRoles(ctx, req.msg.Community)
	if err != nil {
		return err
	}

	var list strings.Builder

	for _, address := range roles {
		role, err := req.role(ctx, string(address))
		if isRefusal(err) {
			// The community deleted the role.
			continue
		}

		if err != nil {
			return err
		}

		fmt.Fprintf(&list, "• %s\n", role.Name)
	}

	if list.Len() == 0 {
		return req.reply(ctx, "There are no roles to pick yet.")
	}

	return req.reply(ctx, "Roles you can pick:\n%sUse `%sjoin <role>` or `%sleave <role>`.", list.String(), a.prefix, a.prefix)
}

func (a *App) offerRole(ctx context.Context, req request, ref string) error {
	role, err := req.role(ctx, ref)
	if err != nil {
		return err
	}

	err = req.authorize(ctx, bot.GrantRole, role.Address)
	if err != nil {
		return err
	}

	return a.store.addSelfRole(ctx, req.msg.Community, role.Address)
}

func (a *App) withdrawRole(ctx context.Context, req request, ref string) error {
	role, err := req.role(ctx, ref)
	if err != nil {
		return err
	}

	err = req.authorize(ctx, bot.GrantRole, role.Address)
	if err != nil {
		return err
	}

	removed, err := a.store.removeSelfRole(ctx, req.msg.Community, role.Address)
	if err != nil {
		return err
	}

	if !removed {
		return bot.Refuse("%s is not on the list.", role.Name)
	}

	return nil
}

func (a *App) joinCommand() *serverCommand {
	const name = "join"

	return a.command(name, "Pick a role for yourself", "join <role>", []string{"join Gamers"},
		func(ctx context.Context, req request) error {
			role, err := a.selfRole(ctx, req, name)
			if err != nil {
				return err
			}

			err = req.server.GiveRole(ctx, req.msg.Community, req.msg.User, role)
			if err != nil {
				return fmt.Errorf("give role: %w", err)
			}

			return nil
		})
}

func (a *App) leaveCommand() *serverCommand {
	const name = "leave"

	return a.command(name, "Drop a role you picked", "leave <role>", []string{"leave Gamers"},
		func(ctx context.Context, req request) error {
			role, err := a.selfRole(ctx, req, name)
			if err != nil {
				return err
			}

			err = req.server.TakeRole(ctx, req.msg.Community, req.msg.User, role)
			if err != nil {
				return fmt.Errorf("take role: %w", err)
			}

			return nil
		})
}

// selfRole returns the role the request names, if members may pick it.
func (a *App) selfRole(ctx context.Context, req request, name string) (bot.Address, error) {
	if req.args == "" {
		return "", a.usage(name)
	}

	role, err := req.role(ctx, req.args)
	if err != nil {
		return "", err
	}

	offered, err := a.store.selfRoles(ctx, req.msg.Community)
	if err != nil {
		return "", err
	}

	if !slices.Contains(offered, role.Address) {
		return "", bot.Refuse("%s is not a role you can pick. See `%sroles`.", role.Name, a.prefix)
	}

	return role.Address, nil
}

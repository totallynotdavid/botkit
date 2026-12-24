// Package roles is the module that lets members pick roles from a list, and
// gives one to every new member.
package roles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const moduleName = "roles"

// autoKey is the role every new member gets.
const autoKey = "auto"

// roleParam names the parameter that takes a role.
const roleParam = "role"

type roles struct {
	store    *store
	settings *module.Settings
}

// New is a module.New.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	settings, err := module.OpenSettings(ctx, host, moduleName)
	if err != nil {
		return module.Module{}, fmt.Errorf("set up roles: %w", err)
	}

	store, err := newStore(ctx, host.Database)
	if err != nil {
		return module.Module{}, err
	}

	feature := &roles{store: store, settings: settings}

	return module.Module{Name: moduleName, About: "Lets members pick their roles.", Commands: feature.commands(), OnJoin: feature.giveAutomatic}, nil
}

func (r *roles) commands() []module.Command {
	picked := []messaging.Param{{Name: roleParam, Description: "A role from the list", Kind: messaging.Role, Required: true}}

	return []module.Command{
		{
			Name:        moduleName,
			Description: "Show the roles you can pick, or change the list",
			Usage:       "roles [add <@role> | remove <@role>]",
			Examples:    []string{moduleName, "roles add @Gamers", "roles remove @Gamers"},
			Params: []messaging.Param{
				{Name: "change", Description: "What to do with the role", Choices: []string{"add", "remove"}},
				{Name: roleParam, Description: "The role to add or remove", Kind: messaging.Role},
			},
			Run: r.list,
		},
		{
			Name:        "join",
			Description: "Pick a role for yourself",
			Usage:       "join <role>",
			Examples:    []string{"join Gamers"},
			Params:      picked,
			Does:        []messaging.Action{messaging.GrantRole},
			Run:         r.join,
		},
		{
			Name:        "leave",
			Description: "Drop a role you picked",
			Usage:       "leave <role>",
			Examples:    []string{"leave Gamers"},
			Params:      picked,
			Does:        []messaging.Action{messaging.GrantRole},
			Run:         r.leave,
		},
		{
			Name:        "autorole",
			Description: "Give a role to every new member",
			Usage:       "autorole <@role> | off",
			Examples:    []string{"autorole @Member", "autorole off"},
			Params:      []messaging.Param{{Name: roleParam, Description: "A role's name or mention, or off", Required: true}},
			Does:        []messaging.Action{messaging.GrantRole},
			Run:         r.configureAutomatic,
		},
	}
}

func (r *roles) list(ctx context.Context, req module.Request) error {
	verb, ref := module.CutWord(req.Args)

	switch {
	case verb == "":
		return r.show(ctx, req)
	case verb == "add" && ref != "":
		return r.offer(ctx, req, ref)
	case verb == "remove" && ref != "":
		return r.withdraw(ctx, req, ref)
	default:
		return req.Incomplete()
	}
}

func (r *roles) show(ctx context.Context, req module.Request) error {
	_, err := req.Roles()
	if err != nil {
		return err
	}

	offered, err := r.store.offered(ctx, req.Message.Community)
	if err != nil {
		return err
	}

	var list strings.Builder

	for _, address := range offered {
		role, err := req.Role(ctx, string(address))
		if _, deleted := errors.AsType[*messaging.RefusalError](err); deleted {
			continue
		}

		if err != nil {
			return err
		}

		fmt.Fprintf(&list, "• %s\n", role.Name)
	}

	if list.Len() == 0 {
		return req.Reply(ctx, "There are no roles to pick yet.")
	}

	return req.Reply(ctx, "Roles you can pick:\n%sUse `%sjoin <role>` or `%sleave <role>`.", list.String(), req.Prefix, req.Prefix)
}

func (r *roles) offer(ctx context.Context, req module.Request, ref string) error {
	role, err := grantable(ctx, req, ref)
	if err != nil {
		return err
	}

	return r.store.add(ctx, req.Message.Community, role.Address)
}

func (r *roles) withdraw(ctx context.Context, req module.Request, ref string) error {
	role, err := grantable(ctx, req, ref)
	if err != nil {
		return err
	}

	removed, err := r.store.remove(ctx, req.Message.Community, role.Address)
	if err != nil {
		return err
	}

	if !removed {
		return messaging.Refuse("%s is not on the list.", role.Name)
	}

	return nil
}

func (r *roles) join(ctx context.Context, req module.Request) error {
	server, err := req.Roles()
	if err != nil {
		return err
	}

	role, err := r.picked(ctx, req)
	if err != nil {
		return err
	}

	err = server.GiveRole(ctx, req.Message.Community, req.Message.User, role)
	if err != nil {
		return fmt.Errorf("give role: %w", err)
	}

	return nil
}

func (r *roles) leave(ctx context.Context, req module.Request) error {
	server, err := req.Roles()
	if err != nil {
		return err
	}

	role, err := r.picked(ctx, req)
	if err != nil {
		return err
	}

	err = server.TakeRole(ctx, req.Message.Community, req.Message.User, role)
	if err != nil {
		return fmt.Errorf("take role: %w", err)
	}

	return nil
}

// picked returns the role the request names, if members may pick it.
func (r *roles) picked(ctx context.Context, req module.Request) (messaging.Address, error) {
	if req.Args == "" {
		return "", req.Incomplete()
	}

	role, err := req.Role(ctx, req.Args)
	if err != nil {
		return "", err
	}

	offered, err := r.store.offered(ctx, req.Message.Community)
	if err != nil {
		return "", err
	}

	if !slices.Contains(offered, role.Address) {
		return "", messaging.Refuse("%s is not a role you can pick. See `%sroles`.", role.Name, req.Prefix)
	}

	return role.Address, nil
}

func (r *roles) configureAutomatic(ctx context.Context, req module.Request) error {
	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	switch req.Args {
	case "":
		return req.Incomplete()
	case "off":
		return r.settings.Set(ctx, req.Message.Community, autoKey, "")
	}

	role, err := grantable(ctx, req, req.Args)
	if err != nil {
		return err
	}

	return r.settings.Set(ctx, req.Message.Community, autoKey, string(role.Address))
}

func (r *roles) giveAutomatic(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error {
	role, err := r.settings.Get(ctx, join.Community, autoKey)
	if err != nil || role == "" {
		return err
	}

	community, err := chat.Community()
	if err != nil {
		return fmt.Errorf("reach the community: %w", err)
	}

	server, ok := community.(messaging.Roles)
	if !ok {
		return nil
	}

	err = server.GiveRole(ctx, join.Community, join.User, messaging.Address(role))
	if err != nil {
		return fmt.Errorf("give automatic role %s: %w", role, err)
	}

	return nil
}

// grantable returns the role the user named, if the author may give it.
func grantable(ctx context.Context, req module.Request, ref string) (messaging.Entity, error) {
	role, err := req.Role(ctx, ref)
	if err != nil {
		return messaging.Entity{}, err
	}

	err = req.Authorize(ctx, messaging.GrantRole, role.Address)
	if err != nil {
		return messaging.Entity{}, err
	}

	return role, nil
}

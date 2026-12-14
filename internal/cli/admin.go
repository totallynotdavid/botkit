package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/messaging"
)

// adminLabel is the registered_by of everyone the operator registers.
const adminLabel = "cli"

var errChangeRank = errors.New("remove the user first to change the rank")

// userSubcommand registers the users of a bot that decides by rank. rank is
// the rank a user gets without --rank.
func userSubcommand(rank string) Subcommand {
	return Subcommand{
		Name:  "user",
		Usage: "add <user> [--rank <rank>] | remove <user> | list",
		Run: func(ctx context.Context, operator Operator, args []string) error {
			action, rest, err := choose(args, "add", "remove", "list")
			if err != nil {
				return err
			}

			switch action {
			case "add":
				return addUser(ctx, operator, rest, rank)
			case "remove":
				return removeUser(ctx, operator, rest)
			default:
				return listUsers(ctx, operator, rest)
			}
		},
	}
}

func addUser(ctx context.Context, operator Operator, args []string, defaultRank string) error {
	flags := flag.NewFlagSet("user add", flag.ContinueOnError)
	rank := flags.String("rank", defaultRank, "the rank the user gets")

	user, err := addressOperand(flags, args, operator.ParseUser)
	if err != nil {
		return err
	}

	err = operator.Users.RegisterUser(ctx, user, *rank, adminLabel)
	if errors.Is(err, auth.ErrRankNotFound) {
		return fmt.Errorf("rank %q: %w", *rank, err)
	}

	if err != nil {
		return describeAuthError(err, user)
	}

	return operator.say("added %s as %s\n", user, *rank)
}

func removeUser(ctx context.Context, operator Operator, args []string) error {
	user, err := addressOperand(flag.NewFlagSet("user remove", flag.ContinueOnError), args, operator.ParseUser)
	if err != nil {
		return err
	}

	err = operator.Users.DeactivateUser(ctx, user)
	if err != nil {
		return describeAuthError(err, user)
	}

	return operator.say("removed %s\n", user)
}

func listUsers(ctx context.Context, operator Operator, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%w: list takes no arguments", ErrUsage)
	}

	users, err := operator.Users.ListUsers(ctx)
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}

	rows := [][]string{{"USER", "RANK", "SINCE", "BY"}}
	for _, user := range users {
		rows = append(rows, []string{user.ID, user.Rank, user.RegisteredAt.Format(time.DateOnly), user.RegisteredBy})
	}

	return operator.Table(rows...)
}

func groupSubcommand() Subcommand {
	return Subcommand{
		Name:  "group",
		Usage: "add <group> | remove <group> | list",
		Run: func(ctx context.Context, operator Operator, args []string) error {
			action, rest, err := choose(args, "add", "remove", "list")
			if err != nil {
				return err
			}

			switch action {
			case "add":
				return addGroup(ctx, operator, rest)
			case "remove":
				return removeGroup(ctx, operator, rest)
			default:
				return listGroups(ctx, operator, rest)
			}
		},
	}
}

func addGroup(ctx context.Context, operator Operator, args []string) error {
	group, err := addressOperand(flag.NewFlagSet("group add", flag.ContinueOnError), args, operator.ParseGroup)
	if err != nil {
		return err
	}

	err = operator.Users.RegisterGroup(ctx, group, adminLabel)
	if err != nil {
		return describeAuthError(err, group)
	}

	return operator.say("added group %s\n", group)
}

func removeGroup(ctx context.Context, operator Operator, args []string) error {
	group, err := addressOperand(flag.NewFlagSet("group remove", flag.ContinueOnError), args, operator.ParseGroup)
	if err != nil {
		return err
	}

	err = operator.Users.DeactivateGroup(ctx, group)
	if err != nil {
		return describeAuthError(err, group)
	}

	return operator.say("removed group %s\n", group)
}

func listGroups(ctx context.Context, operator Operator, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%w: list takes no arguments", ErrUsage)
	}

	groups, err := operator.Users.ListGroups(ctx)
	if err != nil {
		return fmt.Errorf("list groups: %w", err)
	}

	rows := [][]string{{"GROUP", "SINCE", "BY"}}
	for _, group := range groups {
		rows = append(rows, []string{group.ID, group.RegisteredAt.Format(time.DateOnly), group.RegisteredBy})
	}

	return operator.Table(rows...)
}

func (o Operator) say(format string, args ...any) error {
	_, err := fmt.Fprintf(o.Out, format, args...)
	if err != nil {
		return fmt.Errorf("write result: %w", err)
	}

	return nil
}

// addressOperand parses the arguments of a subcommand that takes one address
// and flags, and returns the address as auth stores it.
func addressOperand(flags *flag.FlagSet, args []string, parse func(string) (messaging.Address, error)) (string, error) {
	operand, err := parseOperand(flags, args)
	if err != nil {
		return "", err
	}

	if operand == "" {
		return "", fmt.Errorf("%w: an address is required", ErrUsage)
	}

	address, err := parse(operand)
	if err != nil {
		return "", err
	}

	return string(address), nil
}

// describeAuthError names the address in a refusal from auth, and says how to
// get past it when there is a way.
func describeAuthError(err error, address string) error {
	switch {
	case errors.Is(err, auth.ErrUserExists):
		return fmt.Errorf("%s: %w; %w", address, err, errChangeRank)
	case errors.Is(err, auth.ErrInvalidInput):
		return fmt.Errorf("%w: %w", ErrUsage, err)
	case errors.Is(err, auth.ErrGroupExists), errors.Is(err, auth.ErrUserNotFound), errors.Is(err, auth.ErrGroupNotRegistered):
		return fmt.Errorf("%s: %w", address, err)
	default:
		return err
	}
}

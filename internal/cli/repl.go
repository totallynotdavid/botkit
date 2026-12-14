package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

type replOptions struct {
	owner bool
}

// RunREPL builds a bot over SQLite state and an in-memory transport. It never
// connects to a platform, so callers can run a complete text
// conversation without an account. The REPL user is a normal configured rank by
// default; the command-line runner exposes an owner switch for administration
// and debugging.
func RunREPL(ctx context.Context, cmd Command, env *config.Env, log *slog.Logger, input io.Reader, out io.Writer) error {
	cfg, err := readSettings(cmd, env)
	if err != nil {
		return err
	}

	return repl(ctx, cfg, log, input, out, replOptions{})
}

func repl(ctx context.Context, cfg settings, log *slog.Logger, input io.Reader, out io.Writer, opts replOptions) (err error) {
	user := replUser(cfg, opts.owner)
	if opts.owner {
		cfg.shared.Owners = append(cfg.shared.Owners, user)
	}

	setup, err := prepare(ctx, cfg, log)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, setup.close()) }()

	if !opts.owner {
		err = registerREPLUser(ctx, setup.users, cfg.ranks, user)
		if err != nil {
			return err
		}
	}

	return runREPLSession(ctx, setup, cfg, newScene(cfg, user), log, input, out)
}

func registerREPLUser(ctx context.Context, users *auth.Service, ranks []auth.Rank, user messaging.Address) error {
	if len(ranks) == 0 {
		return nil
	}

	err := users.RegisterUser(ctx, string(user), ranks[0].Name, "offline-repl")
	if errors.Is(err, auth.ErrUserExists) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("register offline REPL user: %w", err)
	}

	return nil
}

func runREPLSession(ctx context.Context, setup prepared, cfg settings, stage scene, log *slog.Logger, input io.Reader, out io.Writer) error {
	runCtx, stop := context.WithCancel(ctx)

	defer stop()

	done := startREPLRuntime(runCtx, stage.transport, setup, cfg, log)

	err := stage.client.WaitConnected(runCtx)
	if err != nil {
		runErr := stopREPLRuntime(stop, done)
		if runErr != nil {
			return errors.Join(fmt.Errorf("wait for fake connection: %w", err), runErr)
		}

		return fmt.Errorf("wait for fake connection: %w", err)
	}

	err = writeREPLHeader(out, stage.hint)
	if err != nil {
		runErr := stopREPLRuntime(stop, done)
		if runErr != nil {
			return errors.Join(err, runErr)
		}

		return err
	}

	loopErr := runREPLLoop(runCtx, stage, input, out)

	runErr := stopREPLRuntime(stop, done)

	if loopErr != nil {
		return errors.Join(loopErr, runErr)
	}

	return runErr
}

func stopREPLRuntime(stop context.CancelFunc, done <-chan error) error {
	stop()

	err := <-done
	if err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("REPL bot: %w", err)
	}

	return nil
}

// startREPLRuntime leaves out the Chats setting: it names real chats, and the
// REPL has only its own.
func startREPLRuntime(ctx context.Context, client messaging.Transport, setup prepared, cfg settings, log *slog.Logger) <-chan error {
	runtime := bot.New(client, setup.built.App, log, bot.Options{
		Groups:      cfg.groups,
		OwnMessages: cfg.shared.OwnMessages,
		AllowOnly:   cfg.shared.AllowOnly,
		Limiter:     setup.limiter,
		MaxInFlight: cfg.shared.MaxInFlight,
	})

	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx) }()

	return done
}

func writeREPLHeader(out io.Writer, hint string) error {
	header := "Offline bot REPL — no login is used. Type :quit to exit."
	if hint != "" {
		header += "\n" + hint
	}

	_, err := fmt.Fprintln(out, header)
	if err != nil {
		return fmt.Errorf("write REPL header: %w", err)
	}

	return nil
}

func runREPLLoop(ctx context.Context, stage scene, input io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(input)

	for {
		err := writePrompt(out)
		if err != nil {
			return err
		}

		if !scanner.Scan() {
			break
		}

		text := strings.TrimSpace(scanner.Text())
		if text == ":quit" || text == ":exit" {
			return nil
		}

		if text == "" {
			continue
		}

		err = runREPLTurn(ctx, stage, text, out)
		if err != nil {
			return err
		}
	}

	err := scanner.Err()
	if err != nil {
		return fmt.Errorf("read REPL input: %w", err)
	}

	return nil
}

func writePrompt(out io.Writer) error {
	_, err := fmt.Fprint(out, "you> ")
	if err != nil {
		return fmt.Errorf("write REPL prompt: %w", err)
	}

	return nil
}

func runREPLTurn(ctx context.Context, stage scene, text string, out io.Writer) error {
	beforeSent := len(stage.client.Sent())
	beforeReactions := len(stage.client.Reactions())

	stage.act(text)

	err := stage.client.WaitForWork(ctx)
	if err != nil {
		return fmt.Errorf("wait for bot reply: %w", err)
	}

	return printReplies(out, stage, beforeSent, beforeReactions)
}

func printReplies(out io.Writer, stage scene, sent, reactions int) error {
	replies := stage.client.Sent()[sent:]

	newReactions := stage.client.Reactions()[reactions:]
	if len(replies) == 0 && len(newReactions) == 0 {
		_, err := fmt.Fprintln(out, "bot> (no reply)")
		if err != nil {
			return fmt.Errorf("write no-reply notice: %w", err)
		}
	}

	for _, reply := range replies {
		err := printReply(out, stage.chat, reply)
		if err != nil {
			return err
		}
	}

	for _, reaction := range newReactions {
		_, err := fmt.Fprintf(out, "bot> reaction %s\n", reaction.Emoji)
		if err != nil {
			return fmt.Errorf("write bot reaction: %w", err)
		}
	}

	return nil
}

// printReply writes what the bot sent. It names the chat when that is not the
// one the user writes in.
func printReply(out io.Writer, chat messaging.Address, reply fake.Sent) error {
	body := reply.Text

	switch {
	case reply.Image != nil:
		body = fmt.Sprintf("[image %s, %d bytes]", reply.Image.MIME, len(reply.Image.Data))
	case reply.Sticker != nil:
		kind := "sticker"
		if reply.Sticker.Animated {
			kind = "animated sticker"
		}

		body = fmt.Sprintf("[%s, %d bytes]", kind, len(reply.Sticker.Data))
	case reply.Audio != nil:
		body = fmt.Sprintf("[audio %s, %d bytes]", reply.Audio.MIME, len(reply.Audio.Data))
	}

	if reply.To != chat {
		body = label(reply.To) + " " + body
	}

	_, err := fmt.Fprintf(out, "bot> %s\n", body)
	if err != nil {
		return fmt.Errorf("write bot reply: %w", err)
	}

	return nil
}

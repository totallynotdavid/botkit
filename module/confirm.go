package module

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const confirmWait = time.Minute

// Confirm asks the user to agree to what question says. Its error is a
// *messaging.RefusalError unless they do. An AI does not see the question, so
// nothing that the AI reads can answer it.
func (r Request) Confirm(ctx context.Context, question string) error {
	answer, err := r.Chat.Ask(ctx, strings.TrimSpace(question)+" Write `yes` within a minute to confirm.", confirmWait)
	if errors.Is(err, messaging.ErrNoAnswer) {
		return messaging.Refuse("They did not confirm it in time, so nothing changed.")
	}

	if err != nil {
		return fmt.Errorf("ask to confirm: %w", err)
	}

	said := strings.ToLower(strings.TrimSpace(answer.WithoutTag()))
	if !slices.Contains([]string{"yes", "sí", "si"}, said) {
		return messaging.Refuse("They did not confirm it, so nothing changed.")
	}

	return nil
}

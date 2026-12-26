package tone

import (
	"context"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func (t tones) page() []module.Section {
	type manner struct {
		Chat messaging.Address `label:"Chat"`
		Tone string            `about:"In a few words, such as: informal, with dry humour" label:"How to sound"`
	}

	type change struct {
		Tone string `about:"In a few words. Leave it empty for the usual tone" label:"How to sound" optional:"true"`
	}

	choose := func(ctx context.Context, chat messaging.Address, tone string) (string, error) {
		_, err := t.set(ctx, chat, tone)

		return "Saved.", err
	}

	return []module.Section{{
		Title: "Tones",
		About: "How the bot sounds in the chats that chose it.",
		Read:  t.read,
		Actions: []module.Action{{
			Label: "Choose for a chat",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, asked manner) (string, error) {
				return choose(ctx, asked.Chat, asked.Tone)
			}),
		}},
		RowActions: []module.Action{{
			Label: "Change",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, chat string, asked change) (string, error) {
				return choose(ctx, messaging.Address(chat), asked.Tone)
			}),
		}},
	}}
}

func (t tones) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	content := module.Content{Columns: []string{"Chat", "Tone"}, Empty: "The bot sounds as usual everywhere."}

	chosen, err := t.store.all(ctx)
	for _, one := range chosen {
		content.Rows = append(content.Rows, module.Row{
			ID: string(one.Chat), Cells: []any{visit.Chat(ctx, one.Chat), one.Tone}, Values: map[string]any{"tone": one.Tone},
		})
	}

	return content, err
}

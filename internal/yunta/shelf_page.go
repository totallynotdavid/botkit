package yunta

import (
	"context"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

type stickerName struct {
	Name string `about:"What people call it"`
}

func (s *stickers) page() []module.Section {
	return []module.Section{{
		Title:   titleStickers,
		About:   "Every sticker that someone sent or had made, in any chat. All chats share them, and nobody is told that they are kept.",
		Read:    s.read,
		Picture: s.picture,
		RowActions: []module.Action{{
			Label: "Rename",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, asked stickerName) (string, error) {
				id, err := numbered(row)
				if err != nil {
					return "", err
				}

				_, err = s.nameTo(ctx, id, asked.Name)

				return "Renamed.", err
			}),
		}, {
			Label: labelDelete, Confirm: "Delete this sticker from every chat? It comes back when someone sends it again.",
			Run: module.Submits(func(ctx context.Context, _ module.Visit, row string, _ struct{}) (string, error) {
				unwanted, err := numbered(row)
				if err != nil {
					return "", err
				}

				err = s.library.refuse(unwanted)
				if err != nil {
					return "", err
				}

				return saidDeleted, s.shelf.drop(ctx, unwanted)
			}),
		}},
	}}
}

func (s *stickers) read(ctx context.Context, visit module.Visit) (module.Content, error) {
	const all = -1

	everything, err := s.shelf.newest(ctx, all)
	if err != nil {
		return module.Content{}, err
	}

	content := module.Content{
		Columns: []string{"Name", "Shows", "Number", "First seen in", "Sound", "Since"},
		Empty:   "None yet. The bot keeps those that people send.",
	}

	for index := range everything {
		one := &everything[index]

		sound := ""
		if one.hasSound {
			sound = "plays a sound"
		}

		from := "the library"
		if one.chat != "" {
			from = visit.Chat(ctx, one.chat)
		}

		content.Rows = append(content.Rows, module.Row{
			ID:     one.number(),
			Cells:  []any{one.title(), one.about, one.number(), from, sound, one.at},
			Values: map[string]any{"name": one.title()},
		})
	}

	return content, nil
}

func (s *stickers) picture(ctx context.Context, row string) (messaging.Image, error) {
	id, err := numbered(row)
	if err != nil {
		return messaging.Image{}, err
	}

	_, made, err := s.shelf.take(ctx, id)

	return messaging.Image{Data: made.Data, MIME: media.StickerMIME}, err
}

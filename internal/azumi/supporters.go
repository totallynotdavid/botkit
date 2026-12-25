package azumi

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/risinghq/botkit/module"
)

const (
	supportersFeature = "supporters"

	// supportersPerMinute is how many answers they get without a setting.
	supportersPerMinute = 5

	// maxPoints is the most that one vote weighs, so that nobody can buy the roadmap.
	maxPoints = 5
)

const supportersGuide = `The people who chipped in to run you:
- When someone asks who supports you or who pays for you, look the list up. It has no amounts, so never give or guess one.
- Never ask for money, and never bring it up yourself. Nobody has to give anything.
- `

// supporters are the people who helped to pay for the bot or to build it.
type supporters struct {
	store supportersStore
	// chipIn is what the operator says to someone who wants to help, or empty.
	chipIn string
}

func (s supporters) module() module.Module {
	return module.Module{
		Name: supportersFeature, About: "Says who has chipped in to run it, and never how much.",
		Guide: s.guide(), Page: s.page(),
		Tools: []module.Tool{{
			Name:        "list_supporters",
			Description: "Look up who has chipped in to run you, and how each of them helped.",
			Place:       module.InBoth, Unasked: true,
			Run: module.Takes(func(ctx context.Context, _ module.Request, _ struct{}) (string, error) {
				return s.told(ctx)
			}),
		}},
	}
}

func (s supporters) guide() string {
	if s.chipIn == "" {
		return supportersGuide + "When someone wants to help, point them at your code. Your operator has set up no way to give money."
	}

	return supportersGuide + "When someone wants to help, pass on what your operator says about it: " + s.chipIn
}

// told is the list for the model, which passes it on to anyone.
func (s supporters) told(ctx context.Context) (string, error) {
	all, err := s.store.all(ctx)
	if err != nil {
		return "", err
	}

	if len(all) == 0 {
		return "Nobody yet.", nil
	}

	lines := make([]string, 0, len(all))

	for _, one := range all {
		line := "- " + one.name + ", " + one.via
		if one.note != "" {
			line += ": " + one.note
		}

		lines = append(lines, line)
	}

	return strings.Join(lines, "\n"), nil
}

// identitiesIn takes apart what the operator typed. Spaces separate nothing, because
// people write phone numbers with them.
func identitiesIn(typed string) []string {
	var found []string

	for _, one := range strings.FieldsFunc(typed, func(letter rune) bool { return strings.ContainsRune(",;\n", letter) }) {
		if own := identityOf(one); own != "" {
			found = append(found, own)
		}
	}

	return found
}

var phoneNumber = regexp.MustCompile(`^\+?\d[\d\s().-]{5,}$`)

// identityOf brings an address of a service, and a number or a name as the operator
// types it, to one form.
func identityOf(text string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(text), "@"), "@")
	// WhatsApp adds the device to some addresses.
	name, _, _ = strings.Cut(name, ":")
	name = strings.TrimSpace(name)

	if !phoneNumber.MatchString(name) {
		return strings.ToLower(name)
	}

	return strings.Map(func(letter rune) rune {
		if unicode.IsDigit(letter) {
			return letter
		}

		return -1
	}, name)
}

package whatsapp_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit/whatsapp"
)

func TestTextMessageShowsMarkdownAsWhatsAppMarks(t *testing.T) {
	t.Parallel()

	fence := strings.Repeat("`", 3)

	for name, test := range map[string]struct{ text, want string }{
		"bold":                    {"a **b c**, d", "a *b c*, d"},
		"bold twice":              {"**a** and **b**", "*a* and *b*"},
		"bold and italic":         {"***a***", "*_a_*"},
		"bold list item":          {"* **Key**: value", "* *Key*: value"},
		"strike":                  {"~~old~~ new", "~old~ new"},
		"strike in bold":          {"**a ~~b~~**", "*a ~b~*"},
		"heading":                 {"## The **big** one\ntext", "*The big one*\ntext"},
		"link":                    {"[docs](https://a.pe/b)", "docs (https://a.pe/b)"},
		"link to itself":          {"[https://a.pe](https://a.pe)", "https://a.pe"},
		"code":                    {"`a **b**`", "`a **b**`"},
		"code block":              {fence + "\n# a\n**b**\n" + fence, fence + "\n# a\n**b**\n" + fence},
		"code block language":     {fence + "go\nx := 1\n" + fence, fence + "\nx := 1\n" + fence},
		"address holding a mark":  {"https://a.pe/~~b~~", "https://a.pe/~~b~~"},
		"mark inside a word":      {"2**3**4", "2**3**4"},
		"unclosed":                {"a **b", "a **b"},
		"hash that is no heading": {"#tag", "#tag"},
		"single marks":            {"*a* _b_", "*a* _b_"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client := new(whatsapp.Client)
			if got := client.TextMessage(t.Context(), jid("51900000001@s.whatsapp.net"), test.text).GetConversation(); got != test.want {
				t.Errorf("sent %q, want %q", got, test.want)
			}
		})
	}
}

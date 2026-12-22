package telegram

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf16"
)

// The groups of markup. The last alternative without a group is a bare web
// address, which may hold any of the marks and stays as written.
const (
	groupFenceLanguage = iota + 1
	groupFence
	groupCode
	groupHeading
	groupBoldItalic
	groupBold
	groupStrike
	groupLinkText
	groupLinkAddress
)

var markup = regexp.MustCompile("(?m)" + strings.Join([]string{
	"```(?:([\\w+#-]+)\n)?((?s:.*?))\n?[ \t]*```",
	"`([^`\n]+)`",
	`^#{1,6} +(\S.*)$`,
	`\*\*\*(\S|\S.*?\S)\*\*\*`,
	`\*\*(\S|\S.*?\S)\*\*`,
	`~~(\S|\S.*?\S)~~`,
	`\[([^\]\n]+)\]\(((?:https?://|tg://user\?id=)[^)\s]+)\)`,
	`https?://\S+`,
}, "|"))

// format rewrites the Markdown a bot writes into Telegram's HTML: code, bold,
// strikethrough, headings and links. Everything else is escaped, so text a user
// wrote cannot break the message. A single * or _ stays as written.
func format(text string) string {
	var out strings.Builder

	end := 0

	for _, match := range markup.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(html.EscapeString(text[end:match[0]]))
		out.WriteString(formatMatch(text, match))

		end = match[1]
	}

	out.WriteString(html.EscapeString(text[end:]))

	return out.String()
}

func formatMatch(text string, match []int) string {
	group := func(n int) string {
		if match[2*n] < 0 {
			return ""
		}

		return text[match[2*n]:match[2*n+1]]
	}

	switch {
	case group(groupFence) != "":
		return formatFence(group(groupFenceLanguage), group(groupFence))
	case group(groupCode) != "":
		return "<code>" + html.EscapeString(group(groupCode)) + "</code>"
	case group(groupHeading) != "":
		return "<b>" + format(group(groupHeading)) + "</b>"
	case group(groupBoldItalic) != "":
		return "<b><i>" + format(group(groupBoldItalic)) + "</i></b>"
	case group(groupBold) != "":
		return "<b>" + format(group(groupBold)) + "</b>"
	case group(groupStrike) != "":
		return "<s>" + format(group(groupStrike)) + "</s>"
	case group(groupLinkAddress) != "":
		return `<a href="` + html.EscapeString(group(groupLinkAddress)) + `">` +
			html.EscapeString(group(groupLinkText)) + "</a>"
	default:
		return html.EscapeString(text[match[0]:match[1]])
	}
}

func formatFence(language, code string) string {
	code = html.EscapeString(code)
	if language == "" {
		return "<pre>" + code + "</pre>"
	}

	return `<pre><code class="language-` + html.EscapeString(language) + `">` + code + "</code></pre>"
}

// split cuts text into messages, at a line break or a space when there is one
// in the second half. The first holds up to first characters and the others up
// to maxText. Telegram counts UTF-16 units.
func split(text string, first int) []string {
	var parts []string

	limit := first

	for text != "" {
		end := offset(text, limit)
		if end < len(text) {
			cut := strings.LastIndexByte(text[:end], '\n')
			if cut <= end/2 {
				cut = strings.LastIndexByte(text[:end], ' ')
			}

			if cut > end/2 {
				end = cut
			}
		}

		part := strings.TrimRight(text[:end], " \n")
		if part != "" {
			parts = append(parts, part)
		}

		text = strings.TrimLeft(text[end:], "\n")
		limit = maxText
	}

	return parts
}

// offset is the byte where the first units UTF-16 units of text end.
func offset(text string, units int) int {
	for index, char := range text {
		units -= utf16.RuneLen(char)
		if units < 0 {
			return index
		}
	}

	return len(text)
}

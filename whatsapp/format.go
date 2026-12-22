package whatsapp

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The groups of markup. Alternatives without a group are left as written:
// code, and web addresses, which may hold any of the marks.
const (
	groupHeading = iota + 1
	groupBoldItalic
	groupBold
	groupStrike
	groupLinkText
	groupLinkAddress
)

var (
	markup = regexp.MustCompile("(?m)" + strings.Join([]string{
		"(?s:```.*?```)",
		"`[^`\n]+`",
		`https?://\S+`,
		`^#{1,6} +(\S.*)$`,
		`\*\*\*(\S|\S.*?\S)\*\*\*`,
		`\*\*(\S|\S.*?\S)\*\*`,
		`~~(\S|\S.*?\S)~~`,
		`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`,
	}, "|"))

	// WhatsApp shows the language of a code block as its first line.
	fenceLanguage = regexp.MustCompile("^```[\\w+#-]+\n((?s:.*)\n[ \t]*```)$")
)

// format rewrites the Markdown a bot writes into the marks WhatsApp shows:
// bold, strikethrough, headings and links. A single * or _ stays as written.
func format(text string) string {
	var out strings.Builder

	end := 0

	for _, match := range markup.FindAllStringSubmatchIndex(text, -1) {
		out.WriteString(text[end:match[0]])
		out.WriteString(formatMatch(text, match))

		end = match[1]
	}

	out.WriteString(text[end:])

	return out.String()
}

func formatMatch(text string, match []int) string {
	whole := text[match[0]:match[1]]
	group := func(n int) string {
		if match[2*n] < 0 {
			return ""
		}

		return text[match[2*n]:match[2*n+1]]
	}

	if heading := group(groupHeading); heading != "" {
		return "*" + strings.ReplaceAll(format(heading), "*", "") + "*"
	}

	if address := group(groupLinkAddress); address != "" {
		if group(groupLinkText) == address {
			return address
		}

		return group(groupLinkText) + " (" + address + ")"
	}

	if strings.HasPrefix(whole, "```") {
		return fenceLanguage.ReplaceAllString(whole, "```\n$1")
	}

	// WhatsApp ignores a mark that touches a letter or digit on its outside.
	if insideWord(text, match[0], match[1]) {
		return whole
	}

	return formatMark(whole, group)
}

func formatMark(whole string, group func(int) string) string {
	switch {
	case group(groupBoldItalic) != "":
		return "*_" + format(group(groupBoldItalic)) + "_*"
	case group(groupBold) != "":
		return "*" + format(group(groupBold)) + "*"
	case group(groupStrike) != "":
		return "~" + format(group(groupStrike)) + "~"
	default:
		return whole
	}
}

func insideWord(text string, start, end int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])

	return isWord(before) || isWord(after)
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

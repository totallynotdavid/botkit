package ai

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// maxSources is how many sites an answer names.
const maxSources = 3

// Source is the first page that an answer cites of a site.
type Source struct {
	Site, Page string
}

// Link writes a Markdown link. It shows the site, because titles are long and
// some hold marks or addresses that break the link. A parenthesis in the address
// would end it early.
func (s Source) Link() string {
	return fmt.Sprintf("[%s](%s)", s.Site, strings.NewReplacer("(", "%28", ")", "%29").Replace(s.Page))
}

// written is the answer as it comes in. What the model writes before a search
// only says that it will search, so the answer starts after the last one.
type written struct {
	text    strings.Builder
	sources []Source
}

func (w *written) String() string { return strings.TrimSpace(w.text.String()) }

func (w *written) add(content []anthropic.ContentBlockUnion) {
	for i := range content {
		switch block := content[i].AsAny().(type) {
		case anthropic.ServerToolUseBlock, anthropic.WebSearchToolResultBlock:
			w.text.Reset()
			w.sources = nil
		case anthropic.ToolUseBlock:
			// The text on both sides of a tool is part of the answer.
			w.text.WriteString("\n\n")
		case anthropic.TextBlock:
			w.text.WriteString(block.Text)
			w.cite(block.Citations)
		}
	}
}

func (w *written) cite(citations []anthropic.TextCitationUnion) {
	for index := range citations {
		address := citations[index].URL

		page, err := url.Parse(address)
		if err != nil || page.Host == "" || len(w.sources) == maxSources {
			continue
		}

		site := strings.TrimPrefix(page.Host, "www.")
		if !slices.ContainsFunc(w.sources, func(cited Source) bool { return cited.Site == site }) {
			w.sources = append(w.sources, Source{Site: site, Page: address})
		}
	}
}

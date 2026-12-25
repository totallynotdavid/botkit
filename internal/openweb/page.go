package openweb

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Kinds of file that a page can name.
const (
	Audio = "audio"
	Image = "image"
	Video = "video"
)

// named lists the files of kinds that a page names for its preview in other apps,
// in the order of kinds. It is how a page about one GIF leads to the GIF.
func named(page []byte, address *url.URL, kinds []string) []string {
	found := make(map[string][]string)
	tokens := html.NewTokenizer(bytes.NewReader(page))

	for next := tokens.Next(); next != html.ErrorToken; next = tokens.Next() {
		if next != html.StartTagToken && next != html.SelfClosingTagToken {
			continue
		}

		token := tokens.Token()
		if token.DataAtom != atom.Meta {
			continue
		}

		kind, written := previewed(token.Attr)

		file, err := address.Parse(written)
		if err == nil && written != "" {
			found[kind] = append(found[kind], file.String())
		}
	}

	var files []string
	for _, kind := range kinds {
		files = append(files, found[kind]...)
	}

	return files
}

// previewed is the file that a meta element of the Open Graph protocol names.
func previewed(attributes []html.Attribute) (kind, address string) {
	for _, attribute := range attributes {
		switch attribute.Key {
		case "property", "name":
			kind = strings.TrimPrefix(attribute.Val, "og:")
		case "content":
			address = strings.TrimSpace(attribute.Val)
		}
	}

	return kind, address
}

package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// maxArticle is how much of an article the archive keeps, in characters.
const maxArticle = 4000

// feed is an RSS or an Atom document.
type feed struct {
	Items   []entry `xml:"channel>item"`
	Entries []entry `xml:"entry"`
}

type entry struct {
	Title string `xml:"title"`
	Links []struct {
		Address  string `xml:"href,attr"`
		Relation string `xml:"rel,attr"`
		Text     string `xml:",chardata"`
	} `xml:"link"`
	Description string `xml:"description"`
	Summary     string `xml:"summary"`
	Encoded     string `xml:"encoded"`
	PubDate     string `xml:"pubDate"`
	Date        string `xml:"date"`
	Published   string `xml:"published"`
	Updated     string `xml:"updated"`
}

// readFeed returns the articles of a feed that have a title, a link and a date.
func (b browser) readFeed(ctx context.Context, address string) ([]page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("read the feed %s: %w", address, err)
	}

	body, err := b.fetch(req)
	if err != nil {
		return nil, fmt.Errorf("read the feed %s: %w", address, err)
	}

	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.CharsetReader = charset.NewReaderLabel
	// Many feeds have mistakes, such as the entities of HTML.
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity

	var read feed

	err = decoder.Decode(&read)
	if err != nil {
		return nil, fmt.Errorf("read the feed %s: %w", address, err)
	}

	var pages []page

	entries := slices.Concat(read.Items, read.Entries)
	for position := range entries {
		article := entries[position].page()
		if article.title != "" && article.link != "" && !article.published.IsZero() {
			pages = append(pages, article)
		}
	}

	return pages, nil
}

func (e *entry) page() page {
	var parts []string

	for _, part := range []string{e.Description, e.Summary, e.Encoded} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, textOf(strings.NewReader(part)))
		}
	}

	return page{
		title:     strings.TrimSpace(e.Title),
		text:      shorten(strings.Join(parts, "\n"), maxArticle),
		link:      e.link(),
		published: dateOf(cmp.Or(e.PubDate, e.Published, e.Date, e.Updated)),
	}
}

func (e *entry) link() string {
	for _, one := range e.Links {
		if one.Relation == "" || one.Relation == "alternate" {
			return strings.TrimSpace(cmp.Or(one.Address, one.Text))
		}
	}

	return ""
}

func dateOf(text string) time.Time {
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		date, err := time.Parse(layout, strings.TrimSpace(text))
		if err == nil {
			return date
		}
	}

	return time.Time{}
}

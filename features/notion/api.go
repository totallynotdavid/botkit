package notion

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
)

const (
	foundMost = 15
	// queriedColumns keeps the address of a question about a wide table short.
	queriedColumns = 20

	dataSource = "data_source"

	// Keys that several requests share.
	parentKey = "parent"
	typeKey   = "type"
)

type object = map[string]any

// api is one connection to Notion. Its errors that a person can do something
// about are refusals.
type api struct {
	rest.Client

	// renew is the same connection with a new key, for one whose keys expire.
	renew func(ctx context.Context) (api, error)
}

// item is a page, which may be a row of a database.
type item struct {
	ID     string           `json:"id"`
	URL    string           `json:"url"`
	Values map[string]value `json:"properties"`
}

// hit is a page or a database that a search found.
type hit struct {
	Object  string    `json:"object"`
	ID      string    `json:"id"`
	URL     string    `json:"url"`
	Changed time.Time `json:"last_edited_time"`
	// Name is the title of a database. That of a page is one of its values.
	Name richText `json:"title"`
	// Properties are the values of a page, but the columns of a database.
	Properties json.RawMessage `json:"properties"`
}

func (h *hit) kind() string {
	if h.Object == dataSource {
		return "database"
	}

	return h.Object
}

func (h *hit) title() (string, error) {
	title := h.Name

	if h.Object != dataSource {
		var values map[string]value

		err := json.Unmarshal(h.Properties, &values)
		if err != nil {
			return "", fmt.Errorf("read the title of a page: %w", err)
		}

		for name := range values {
			title = append(title, values[name].Title...)
		}
	}

	return cmp.Or(title.String(), "Untitled"), nil
}

func (a api) search(ctx context.Context, words string) ([]hit, error) {
	question := object{"page_size": foundMost}

	if words = strings.TrimSpace(words); words == "" {
		question["sort"] = object{"timestamp": "last_edited_time", "direction": "descending"}
	} else {
		question["query"] = words
	}

	var found struct {
		Results []hit `json:"results"`
	}

	err := a.ask(ctx, http.MethodPost, "/search", question, &found)

	return found.Results, err
}

func (a api) markdown(ctx context.Context, id string) (string, error) {
	var page struct {
		Markdown string `json:"markdown"`
	}

	err := a.ask(ctx, http.MethodGet, "/pages/"+id+"/markdown", nil, &page)

	return page.Markdown, err
}

type written struct {
	Created time.Time `json:"created_time"`
	Text    richText  `json:"rich_text"`
}

func (a api) comments(ctx context.Context, id string) ([]written, error) {
	var found struct {
		Results []written `json:"results"`
	}

	err := a.ask(ctx, http.MethodGet, "/comments?block_id="+id, nil, &found)

	return found.Results, err
}

func (a api) create(ctx context.Context, parent, title, text string) (link string, err error) {
	var page item

	// Notion takes the first heading as the title.
	err = a.ask(ctx, http.MethodPost, "/pages", object{
		parentKey: object{"page_id": parent}, "markdown": "# " + title + "\n\n" + text,
	}, &page)

	return page.URL, err
}

func (a api) append(ctx context.Context, id, text string) error {
	return a.ask(ctx, http.MethodPatch, "/pages/"+id+"/markdown", object{
		typeKey: "insert_content", "insert_content": object{"content": text, "position": object{typeKey: "end"}},
	}, &struct{}{})
}

func (a api) comment(ctx context.Context, id, text string) error {
	return a.ask(ctx, http.MethodPost, "/comments", object{parentKey: object{"page_id": id}, "markdown": text}, &struct{}{})
}

// table finds a database by its own ID, as in its link, or by that of its data
// source, as in a search.
func (a api) table(ctx context.Context, database string) (table, error) {
	var found struct {
		Sources []struct {
			ID string `json:"id"`
		} `json:"data_sources"`
	}

	err := a.ask(ctx, http.MethodGet, "/databases/"+database, nil, &found)
	if err != nil && !errors.Is(err, errNotFound) {
		return table{}, err
	}

	if len(found.Sources) > 0 {
		database = found.Sources[0].ID
	}

	var source table

	err = a.ask(ctx, http.MethodGet, "/data_sources/"+database, nil, &source)

	return source, err
}

func (a api) rows(ctx context.Context, from table, count int) (rows []item, more bool, err error) {
	names := from.names()
	asked := url.Values{"filter_properties": names[:min(len(names), queriedColumns)]}

	var found struct {
		Results []item `json:"results"`
		More    bool   `json:"has_more"`
	}

	err = a.ask(ctx, http.MethodPost, "/data_sources/"+from.ID+"/query?"+asked.Encode(), object{
		"page_size": count, "sorts": []object{{"timestamp": "last_edited_time", "direction": "descending"}},
	}, &found)

	return found.Results, found.More, err
}

func (a api) row(ctx context.Context, id string) (item, error) {
	var row item

	err := a.ask(ctx, http.MethodGet, "/pages/"+id, nil, &row)

	return row, err
}

func (a api) addRow(ctx context.Context, source string, values object) (link string, err error) {
	var row item

	err = a.ask(ctx, http.MethodPost, "/pages", object{
		parentKey: object{typeKey: "data_source_id", "data_source_id": source}, "properties": values,
	}, &row)

	return row.URL, err
}

func (a api) changeRow(ctx context.Context, id string, values object) error {
	return a.ask(ctx, http.MethodPatch, "/pages/"+id, object{"properties": values}, &struct{}{})
}

var errNotFound = messaging.Refuse("Notion has no such page, or nobody shared it with the bot. " +
	"Someone can share it in Notion, under Connections in the ••• menu of the page.")

func (a api) ask(ctx context.Context, method, path string, body, into any) error {
	err := a.Ask(ctx, method, path, body, into)
	if err == nil {
		return nil
	}

	refused, isRefused := errors.AsType[*rest.StatusError](err)

	switch {
	case !isRefused:
		return fmt.Errorf("ask Notion: %w", err)
	case refused.Code == http.StatusUnauthorized && a.renew != nil:
		return a.askAgain(ctx, method, path, body, into)
	default:
		return fmt.Errorf("ask Notion for %s %s: %w", method, strconv.Quote(path), explain(refused))
	}
}

// askAgain asks with a new key, once: the connection it asks through has no renew.
func (a api) askAgain(ctx context.Context, method, path string, body, into any) error {
	renewed, err := a.renew(ctx)
	if err != nil {
		return err
	}

	return renewed.ask(ctx, method, path, body, into)
}

// explain is what the AI should say of a refusal, or refused itself when that
// tells people nothing.
func explain(refused *rest.StatusError) error {
	switch refused.Code {
	case http.StatusNotFound:
		return errNotFound
	case http.StatusForbidden:
		return messaging.Refuse("The Notion connection of the bot may not do that. Whoever runs the bot can allow it in Notion.")
	case http.StatusTooManyRequests:
		return messaging.Refuse("Notion takes no more questions for now. Try again in a minute.")
	case http.StatusBadRequest:
		var said struct {
			Message string `json:"message"`
		}

		if json.Unmarshal(refused.Body, &said) == nil && said.Message != "" {
			return messaging.Refuse("Notion did not take it: %s", said.Message)
		}
	}

	return refused
}

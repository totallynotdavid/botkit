package sheets

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
)

const maxDownload = 8 << 20

// public reads sheets that anyone with the link can see.
type public struct {
	http *http.Client
	url  string
}

func (p public) read(ctx context.Context, where ref) ([][]string, error) {
	asked := url.Values{"format": {"csv"}}
	if where.tab != "" {
		asked.Set("gid", where.tab)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		p.url+"/spreadsheets/d/"+where.id+"/export?"+asked.Encode(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("ask for a public sheet: %w", err)
	}

	response, err := p.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask for a public sheet: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	// Google answers with its sign-in page for a private sheet.
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/csv") {
		return nil, messaging.Refuse("That sheet is not public. Someone can share it so that anyone with the link can view it, " +
			"or whoever runs the bot can connect it to this chat.")
	}

	reader := csv.NewReader(io.LimitReader(response.Body, maxDownload))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read a public sheet: %w", err)
	}

	return rows, nil
}

// private reads and writes the sheets that people shared with the account of the
// bot.
type private struct {
	rest.Client

	email string
}

type described struct {
	Properties struct {
		Title string `json:"title"`
	} `json:"properties"`
	Sheets []struct {
		Properties struct {
			ID    int64  `json:"sheetId"`
			Title string `json:"title"`
		} `json:"properties"`
	} `json:"sheets"`
}

func (d described) tabs() []string {
	names := make([]string, 0, len(d.Sheets))
	for _, one := range d.Sheets {
		names = append(names, one.Properties.Title)
	}

	return names
}

// tab is the name of the tab with that number, or of the first.
func (d described) tab(number string) string {
	for _, one := range d.Sheets {
		if strconv.FormatInt(one.Properties.ID, 10) == number {
			return quoted(one.Properties.Title)
		}
	}

	if len(d.Sheets) == 0 {
		return ""
	}

	return quoted(d.Sheets[0].Properties.Title)
}

// quoted keeps a tab that is called like a cell, such as Q4, from being read as one.
func quoted(tab string) string { return "'" + strings.ReplaceAll(tab, "'", "''") + "'" }

func (p *private) describe(ctx context.Context, sheet string) (described, error) {
	var found described

	err := p.ask(ctx, http.MethodGet, "/spreadsheets/"+sheet+"?fields=properties.title,sheets.properties(sheetId,title)", nil, &found)

	return found, err
}

type grid struct {
	Range  string     `json:"range,omitempty"`
	Values [][]string `json:"values"`
}

func (p *private) values(ctx context.Context, sheet, cells string) (grid, error) {
	var found grid

	err := p.ask(ctx, http.MethodGet, pathOf(sheet, cells), nil, &found)

	return found, err
}

// asTyped has Google read a formula, a date or a number as if a person typed it.
const asTyped = "valueInputOption=USER_ENTERED"

func (p *private) append(ctx context.Context, sheet, tab string, rows [][]string) (place string, err error) {
	var done struct {
		Updates struct {
			Range string `json:"updatedRange"`
		} `json:"updates"`
	}

	err = p.ask(ctx, http.MethodPost, pathOf(sheet, tab)+":append?insertDataOption=INSERT_ROWS&"+asTyped, grid{Values: rows}, &done)

	return done.Updates.Range, err
}

func (p *private) update(ctx context.Context, sheet, cells string, rows [][]string) (place string, err error) {
	var done struct {
		Range string `json:"updatedRange"`
	}

	err = p.ask(ctx, http.MethodPut, pathOf(sheet, cells)+"?"+asTyped, grid{Range: cells, Values: rows}, &done)

	return done.Range, err
}

func pathOf(sheet, cells string) string {
	return "/spreadsheets/" + sheet + "/values/" + url.PathEscape(cells)
}

func (p *private) ask(ctx context.Context, method, path string, body, into any) error {
	err := p.Ask(ctx, method, path, body, into)

	refused, ok := errors.AsType[*rest.StatusError](err)
	if !ok {
		if err != nil {
			return fmt.Errorf("ask Google Sheets: %w", err)
		}

		return nil
	}

	switch refused.Code {
	case http.StatusForbidden, http.StatusNotFound:
		return messaging.Refuse("The bot cannot open that sheet. Someone has to share it with %s as an editor.", p.email)
	case http.StatusTooManyRequests:
		return messaging.Refuse("Google takes no more questions for now. Try again in a minute.")
	case http.StatusBadRequest:
		var said struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}

		if json.Unmarshal(refused.Body, &said) == nil && said.Error.Message != "" {
			return messaging.Refuse("Google did not take it: %s", said.Error.Message)
		}
	}

	return fmt.Errorf("ask Google Sheets: %w", err)
}

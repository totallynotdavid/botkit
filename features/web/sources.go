package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const perSource = "5"

var errStatus = errors.New("the server refused")

// wikipedia searches the edition of the language, and the English one, which is
// the largest, when that has nothing. It refuses whoever asks it often. The %s in
// its address is the language.
func wikipedia(open browser, address string) source {
	return func(ctx context.Context, words []string, language string) ([]page, error) {
		found, err := searchEdition(ctx, open, strings.ReplaceAll(address, "%s", language), words)
		if err != nil || len(found) > 0 || language == english {
			return found, err
		}

		return searchEdition(ctx, open, strings.ReplaceAll(address, "%s", english), words)
	}
}

func searchEdition(ctx context.Context, open browser, address string, words []string) ([]page, error) {
	parameters := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"},
		"generator": {"search"}, "gsrlimit": {perSource}, "gsrsearch": {strings.Join(words, " ")},
		"prop": {"extracts|info"}, "inprop": {"url"},
		"exintro": {"1"}, "explaintext": {"1"}, "exlimit": {"max"},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+parameters.Encode(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("ask Wikipedia: %w", err)
	}

	var answer struct {
		Query struct {
			Pages []struct {
				Title   string `json:"title"`
				Extract string `json:"extract"`
				Link    string `json:"fullurl"`
			} `json:"pages"`
		} `json:"query"`
	}

	err = open.decode(req, &answer)
	if err != nil {
		return nil, fmt.Errorf("ask Wikipedia: %w", err)
	}

	pages := make([]page, 0, len(answer.Query.Pages))
	for _, found := range answer.Query.Pages {
		pages = append(pages, page{title: found.Title, text: found.Extract, link: found.Link})
	}

	return pages, nil
}

// serper searches Google through serper.dev, which takes a fee for each search.
func serper(open browser, address, key string) source {
	return func(ctx context.Context, words []string, language string) ([]page, error) {
		body, err := json.Marshal(map[string]string{"q": strings.Join(words, " "), "hl": language})
		if err != nil {
			return nil, fmt.Errorf("ask Serper: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("ask Serper: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Api-Key", key)

		var answer struct {
			Organic []struct {
				Title   string `json:"title"`
				Link    string `json:"link"`
				Snippet string `json:"snippet"`
			} `json:"organic"`
		}

		err = open.decode(req, &answer)
		if err != nil {
			return nil, fmt.Errorf("ask Serper: %w", err)
		}

		pages := make([]page, 0, len(answer.Organic))
		for _, found := range answer.Organic {
			pages = append(pages, page{title: found.Title, text: found.Snippet, link: found.Link})
		}

		return pages, nil
	}
}

func (b browser) decode(req *http.Request, answer any) error {
	body, err := b.fetch(req)
	if err != nil {
		return err
	}

	err = json.Unmarshal(body, answer)
	if err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}

	return nil
}

func (b browser) fetch(req *http.Request) ([]byte, error) {
	req.Header.Set("User-Agent", "botkit/1.0")

	response, err := b.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send the request: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", errStatus, response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxPage))
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}

	return body, nil
}

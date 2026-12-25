package yunta

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	coffeePath    = "/coffee"
	coffeeTimeout = 20 * time.Second

	// coffeePages is far more than the pages of 5 that a bot has.
	coffeePages = 40

	// coffeeMeets is how far apart a payment that was pushed and the same one in the
	// list can be. The two have no number in common.
	coffeeMeets = 10 * time.Minute

	anonymous = "Anonymous"
	paidEnd   = ".created"
	refundEnd = ".refunded"
	beginEnd  = ".started"
)

// coffee adds those who pay at Buy Me a Coffee to the supporters: at once, when the
// service calls the hook, and all of them, when the operator asks.
type coffee struct {
	supporters supporters
	api        rest.Client
	// canPull is set with a token for the API, and secret signs what the service sends.
	canPull bool
	secret  string
}

func newCoffee(host module.Host, all supporters) *coffee {
	token := host.Env.String("YUNTA_COFFEE_TOKEN", "")

	return &coffee{
		supporters: all, canPull: token != "", secret: host.Env.String("YUNTA_COFFEE_SECRET", ""),
		api: rest.Client{
			HTTP: &http.Client{
				Timeout: coffeeTimeout,
				// It sends a bad token to its login page.
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			},
			URL:    host.Env.String("YUNTA_COFFEE_API_URL", "https://developers.buymeacoffee.com/api/v1"),
			Header: http.Header{"Authorization": {"Bearer " + token}, "Accept": {"application/json"}},
		},
	}
}

// payment is one time that someone gave. Its key is unique.
type payment struct {
	key, name string
	coffees   int
	at        time.Time
}

// add keeps a new payment. One that the service sent twice counts once.
func (s supporters) add(ctx context.Context, paid payment) (bool, error) {
	isNew, err := module.Change(ctx, s.database, `
INSERT INTO yunta_supporters (name, via, coffees, note, since, payment) VALUES (?, ?, ?, '', ?, ?)
ON CONFLICT (payment) DO NOTHING`,
		paid.name, viaCoffee, max(paid.coffees, 1), paid.at.Unix(), paid.key)
	if err != nil {
		return false, fmt.Errorf("add who paid: %w", err)
	}

	return isNew, nil
}

// hasPushed reports whether the hook already brought a payment of the list.
func (s supporters) hasPushed(ctx context.Context, paid payment) (bool, error) {
	var isThere bool

	err := s.database.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM yunta_supporters WHERE payment LIKE '%.%' AND name = ? AND abs(since - ?) <= ?)`,
		paid.name, paid.at.Unix(), int64(coffeeMeets/time.Second)).Scan(&isThere)
	if err != nil {
		return false, fmt.Errorf("look a payment up: %w", err)
	}

	return isThere, nil
}

func (s supporters) refund(ctx context.Context, key string) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM yunta_supporters WHERE payment = ?`, key)
	if err != nil {
		return fmt.Errorf("take a payment back: %w", err)
	}

	return nil
}

func (c *coffee) hooks() []module.Hook {
	if c.secret == "" {
		return nil
	}

	return []module.Hook{{Pattern: "POST " + coffeePath, Public: true, Handle: c.receive}, {
		Pattern: "GET " + coffeePath, Public: true,
		Handle: func(*http.Request, messaging.Transport) (module.Response, error) {
			return module.Response{Status: http.StatusOK, Notice: &module.Notice{
				Title: "Ready", Text: "Give this address to a webhook of Buy Me a Coffee.",
			}}, nil
		},
	}}
}

// event is what Buy Me a Coffee sends.
type event struct {
	Type string `json:"type"`
	// IsLive is false for the event of the test button.
	IsLive  *bool `json:"live_mode"`
	Created int64 `json:"created"`
	Data    struct {
		ID      json.Number `json:"id"`
		Name    string      `json:"supporter_name"`
		Coffees int         `json:"coffee_count"`
	} `json:"data"`
}

func (c *coffee) receive(request *http.Request, _ messaging.Transport) (module.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return module.Response{}, fmt.Errorf("read an event: %w", err)
	}

	if !c.isSigned(body, request.Header.Get("X-Signature-Sha256")) {
		return module.Response{Status: http.StatusUnauthorized, Body: map[string]string{"error": "The signature is wrong."}}, nil
	}

	var sent event

	err = json.Unmarshal(body, &sent)
	if err != nil {
		return module.Response{ //nolint:nilerr // the sender learns of it.
			Status: http.StatusBadRequest, Body: map[string]string{"error": "This is not an event."},
		}, nil
	}

	return module.Response{Status: http.StatusOK, Body: map[string]bool{"received": true}}, c.take(request.Context(), &sent)
}

func (c *coffee) isSigned(body []byte, signature string) bool {
	given, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}

	want := hmac.New(sha256.New, []byte(c.secret))
	want.Write(body)

	return hmac.Equal(given, want.Sum(nil))
}

// take adds who paid, and removes who got the money back. Other events, such as the
// end of a membership, do not undo that someone helped.
func (c *coffee) take(ctx context.Context, sent *event) error {
	isTest := sent.IsLive != nil && !*sent.IsLive
	if isTest || sent.Data.ID == "" {
		return nil
	}

	kind, isRefund := strings.CutSuffix(sent.Type, refundEnd)
	if isRefund {
		return c.supporters.refund(ctx, kind+paidEnd+":"+sent.Data.ID.String())
	}

	if !strings.HasSuffix(sent.Type, paidEnd) && !strings.HasSuffix(sent.Type, beginEnd) {
		return nil
	}

	_, err := c.supporters.add(ctx, payment{
		key: sent.Type + ":" + sent.Data.ID.String(), name: cmp.Or(sent.Data.Name, anonymous),
		coffees: sent.Data.Coffees, at: time.Unix(sent.Created, 0),
	})

	return err
}

func (c *coffee) pullButton() module.Action {
	return module.Action{
		Label: "Read from Buy Me a Coffee",
		Run: module.Submits(func(ctx context.Context, _ module.Visit, _ string, _ struct{}) (string, error) {
			added, seen, err := c.pull(ctx)
			if err != nil {
				return "", err
			}

			return fmt.Sprintf("Read %s, %d of them new.", counted(seen, "supporter"), added), nil
		}),
	}
}

// paymentPage is a page of the list of Buy Me a Coffee.
type paymentPage struct {
	Data []struct {
		ID      json.Number `json:"support_id"`
		Name    string      `json:"supporter_name"`
		Payer   string      `json:"payer_name"`
		Coffees json.Number `json:"support_coffees"`
		// At is in UTC.
		At string `json:"support_created_on"`
	} `json:"data"`
	Next string `json:"next_page_url"`
}

// pull adds everyone in the list who is not here yet. What the operator changed
// stays as it is.
func (c *coffee) pull(ctx context.Context) (added, seen int, err error) {
	for number := 1; number <= coffeePages; number++ {
		page, isLast, err := c.page(ctx, number)
		if err != nil {
			return added, seen, err
		}

		for _, one := range page {
			isNew, err := c.addListed(ctx, one)
			if err != nil {
				return added, seen, err
			}

			seen++

			if isNew {
				added++
			}
		}

		if isLast {
			break
		}
	}

	return added, seen, nil
}

func (c *coffee) addListed(ctx context.Context, paid payment) (bool, error) {
	isThere, err := c.supporters.hasPushed(ctx, paid)
	if err != nil || isThere {
		return false, err
	}

	return c.supporters.add(ctx, paid)
}

// page reads one page of the list. A list without anyone is an answer without any
// of the fields.
func (c *coffee) page(ctx context.Context, number int) (page []payment, isLast bool, err error) {
	var answer paymentPage

	err = c.api.Ask(ctx, http.MethodGet, fmt.Sprintf("/supporters?page=%d", number), nil, &answer)

	refused, isRefused := errors.AsType[*rest.StatusError](err)
	if isRefused && refused.Code < http.StatusInternalServerError {
		return nil, false, messaging.Refuse("Buy Me a Coffee refused with status %d. Check the token.", refused.Code)
	}

	if err != nil {
		return nil, false, fmt.Errorf("read the list of Buy Me a Coffee: %w", err)
	}

	for _, one := range answer.Data {
		paidAt, err := time.Parse(time.DateTime, one.At)
		if err != nil {
			return nil, false, fmt.Errorf("read when someone paid: %w", err)
		}

		// A count that is no number is one coffee, as add takes it.
		coffees, _ := one.Coffees.Int64() //nolint:errcheck // see above.

		page = append(page, payment{
			key: one.ID.String(), name: cmp.Or(one.Name, one.Payer, anonymous), coffees: int(coffees), at: paidAt,
		})
	}

	return page, answer.Next == "", nil
}

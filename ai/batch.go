package ai

import (
	"context"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

var errNotWritten = errors.New("the API did not write it")

// Order asks for a text that can wait. Orders go to the API in a batch, which
// costs half and is usually done within an hour.
type Order struct {
	// ID tells the orders of a batch apart. It has letters, digits, "-" and "_".
	ID    string
	Rules string
	Text  string
	// MaxTokens also covers what the model thinks.
	MaxTokens int
}

// Done is what became of an Order.
type Done struct {
	Text  string
	Usage Usage
	Err   error
}

// HoldOrder is what an order costs at most.
func (m Model) HoldOrder(one Order) Dollars {
	const bytesPerToken = 2

	input := Dollars((len(one.Rules) + len(one.Text)) / bytesPerToken)

	return perThousand(input*m.price.input + Dollars(one.MaxTokens)*m.price.output).half()
}

// Order sends a batch and returns its ID.
func (m Model) Order(ctx context.Context, orders []Order) (string, error) {
	requests := make([]anthropic.MessageBatchNewParamsRequest, 0, len(orders))

	for _, one := range orders {
		requests = append(requests, anthropic.MessageBatchNewParamsRequest{
			CustomID: one.ID,
			Params: anthropic.MessageBatchNewParamsRequestParams{
				Model:        m.name,
				MaxTokens:    int64(one.MaxTokens),
				System:       []anthropic.TextBlockParam{{Text: one.Rules}},
				Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(one.Text))},
				OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
			},
		})
	}

	batch, err := m.client.Messages.Batches.New(ctx, anthropic.MessageBatchNewParams{Requests: requests})
	if err != nil {
		return "", fmt.Errorf("order a batch: %w", err)
	}

	return batch.ID, nil
}

// Collect returns what became of a batch by the ID of each order, or nil until all
// of them are done.
func (m Model) Collect(ctx context.Context, batch string) (map[string]Done, error) {
	state, err := m.client.Messages.Batches.Get(ctx, batch, anthropic.MessageBatchGetParams{})
	if err != nil {
		return nil, fmt.Errorf("look at the batch %s: %w", batch, err)
	}

	if state.ProcessingStatus != anthropic.MessageBatchProcessingStatusEnded {
		return nil, nil //nolint:nilnil // it is not done yet, and that is no failure.
	}

	results := m.client.Messages.Batches.ResultsStreaming(ctx, batch, anthropic.MessageBatchResultsParams{})
	defer results.Close() //nolint:errcheck // results.Err reports what went wrong.

	found := map[string]Done{}

	for results.Next() {
		one := results.Current()
		found[one.CustomID] = m.done(one.Result)
	}

	err = results.Err()
	if err != nil {
		return nil, fmt.Errorf("read the batch %s: %w", batch, err)
	}

	return found, nil
}

func (m Model) done(result anthropic.MessageBatchResultUnion) Done {
	succeeded, ok := result.AsAny().(anthropic.MessageBatchSucceededResult)
	if !ok {
		// The API charges nothing for these.
		return Done{Err: fmt.Errorf("%w: %s %s", errNotWritten, result.Type, result.Error.Error.Message)}
	}

	var (
		made Done
		text written
	)

	made.Usage.add(succeeded.Message.Usage, m.price)
	made.Usage.Cost = made.Usage.Cost.half()

	text.add(succeeded.Message.Content)
	made.Text = text.String()

	if succeeded.Message.StopReason != anthropic.StopReasonEndTurn || made.Text == "" {
		made.Err = fmt.Errorf("%w: it stopped with %q", ErrNoAnswer, succeeded.Message.StopReason)
	}

	return made
}

// Discard deletes a batch at the API, which would keep its texts for a month.
func (m Model) Discard(ctx context.Context, batch string) error {
	_, err := m.client.Messages.Batches.Delete(ctx, batch, anthropic.MessageBatchDeleteParams{})
	if err != nil {
		return fmt.Errorf("delete the batch %s: %w", batch, err)
	}

	return nil
}

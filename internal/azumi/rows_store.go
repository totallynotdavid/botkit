package azumi

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/risinghq/botkit/module"
)

// This file is what the stores share. It names no table.

// each makes what the bot works with of the rows of a table.
func each[Row, T any](rows []Row, from func(*Row) T) []T {
	made := make([]T, 0, len(rows))

	for i := range rows {
		made = append(made, from(&rows[i]))
	}

	return made
}

// whole is a count as the bot works with it.
func whole(count int64, err error) (int, error) { return int(count), err }

// changed reports whether a statement changed a row.
func changed(rows int64, err error) (bool, error) { return rows > 0, err }

// carried fails with module.ErrNoLoad when there was no row to take to another chat.
func carried(rows int64, err error) error {
	if err == nil && rows == 0 {
		return module.ErrNoLoad
	}

	return err
}

// rowNumber reads the number of a row that a page of the website names. It is 0, which
// no row has, for anything else.
func rowNumber(written string) int64 {
	number, err := strconv.ParseInt(written, 10, 64)
	if err != nil {
		return 0
	}

	return number
}

// list is values as a query takes them, for json_each.
func list[T string | int64](values []T) string {
	if values == nil {
		return "[]" // A null would be one row, which NOT IN matches with nothing.
	}

	encoded, err := json.Marshal(values)
	if err != nil {
		panic(fmt.Sprintf("azumi: encode a list: %v", err)) // Neither type can fail.
	}

	return string(encoded)
}

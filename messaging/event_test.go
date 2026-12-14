package messaging_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/totallynotdavid/botkit/messaging"
)

func TestSessionEndedError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		err  *messaging.SessionEndedError
		want string
	}{
		{&messaging.SessionEndedError{Reason: messaging.NotPaired}, "session ended: not_paired"},
		{
			&messaging.SessionEndedError{Reason: messaging.LoggedOut, Detail: "401: logged out from another device"},
			"session ended: logged_out (401: logged out from another device)",
		},
		{&messaging.SessionEndedError{Reason: messaging.Replaced}, "session ended: replaced"},
		{&messaging.SessionEndedError{Reason: messaging.Banned, Detail: "expires in 2h"}, "session ended: banned (expires in 2h)"},
		{&messaging.SessionEndedError{Reason: messaging.Outdated}, "session ended: outdated"},
		{
			&messaging.SessionEndedError{Reason: messaging.Refused, Detail: "CAT refresh failed"},
			"session ended: refused (CAT refresh failed)",
		},
		{&messaging.SessionEndedError{Reason: 0}, "session ended: SessionEndReason(0)"},
	}

	for _, testCase := range tests {
		if got := testCase.err.Error(); got != testCase.want {
			t.Errorf("Error() = %q, want %q", got, testCase.want)
		}

		var ended *messaging.SessionEndedError
		if !errors.As(fmt.Errorf("run: %w", testCase.err), &ended) || ended.Reason != testCase.err.Reason {
			t.Errorf("errors.As lost the reason through wrapping for %v", testCase.err)
		}
	}
}

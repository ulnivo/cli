package app

import (
	"context"
	"errors"
	"strings"

	"github.com/ulnivo/sdk-go"
)

// describe turns an error into one readable line, with the token removed.
func (a *app) describe(err error) string {
	msg := err.Error()
	if c, e := a.resolve(); e == nil && c.token != "" {
		msg = strings.ReplaceAll(msg, c.token, "***")
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "interrupted; run the same command again to continue"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out: " + msg
	}
	switch ulnivo.ErrorCode(err) {
	case "invalid_api_token", "missing_token", "invalid_token":
		return msg + " (check the token with \"ulnivo login\")"
	case "insufficient_scope", "drive_not_allowed":
		return msg + " (the token lacks the scope or drive for this command)"
	}
	return msg
}

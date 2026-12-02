package tui

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// ErrCheckUnavailable marks a network check that could not run (transport error
// or an unexpected status). Only such a failure may be overridden by the user.
var ErrCheckUnavailable = errors.New("could not check")

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// ValidEmail reports whether s has the shape of an email address. Empty is not
// valid here: fields that allow it check for empty first.
func ValidEmail(s string) bool { return emailRe.MatchString(s) }

func validOptionalEmail(s string) error {
	if s == "" || ValidEmail(s) {
		return nil
	}
	return errors.New("not an email address (want name@host.tld)")
}

func validHandle(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("a GitHub handle is required")
	}
	return nil
}

func validBitwardenURL(s string) error {
	if s != "" && !strings.HasPrefix(s, "https://") {
		return errors.New("must be empty or start with https://")
	}
	return nil
}

// withCheck adds the network check to a field's validator, for the line prompts
// where there is no spinner: the check runs inside the validator, so before the
// next prompt. Only a failure that wraps ErrCheckUnavailable can be overridden,
// by entering the same value again, so offline machines can still init.
func withCheck(base func(string) error, check func(context.Context, string) error, ctx context.Context) func(string) error {
	if check == nil {
		return base
	}
	var failed string
	var hasFailed bool
	return func(v string) error {
		if err := base(v); err != nil || v == "" {
			return err
		}
		if hasFailed && v == failed {
			return nil
		}
		err := check(ctx, v)
		if errors.Is(err, ErrCheckUnavailable) {
			failed, hasFailed = v, true
			return errors.New(err.Error() + " (enter it again to use it anyway)")
		}
		return err
	}
}

var hostnameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)

// validHostname allows empty (the default); the name ends up in ~/.ssh/<hostname>_ed25519.
func validHostname(s string) error {
	if s == "" || hostnameRe.MatchString(s) {
		return nil
	}
	return errors.New("use letters, digits and hyphens only, starting with a letter or digit (max 63)")
}

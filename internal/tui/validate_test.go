package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestValidEmail(t *testing.T) {
	for s, want := range map[string]bool{"a@b.co": true, "a@b": false, "a b@c.d": false, "": false, "x@y@z.com": false} {
		if got := ValidEmail(s); got != want {
			t.Errorf("ValidEmail(%q)=%v want %v", s, got, want)
		}
	}
	if validOptionalEmail("") != nil || validOptionalEmail("a@b") == nil || validOptionalEmail("a@b.co") != nil {
		t.Error("optional email rules wrong")
	}
}

func TestValidHandleRequired(t *testing.T) {
	if validHandle("") == nil || validHandle("  ") == nil || validHandle("octo") != nil {
		t.Error("a handle is required, and any other is format-valid")
	}
}

func TestValidBitwardenURL(t *testing.T) {
	if validBitwardenURL("") != nil || validBitwardenURL("http://x") == nil || validBitwardenURL("https://vault.example") != nil {
		t.Error("empty or https is valid, anything else is not")
	}
}

// On the line prompts the network check runs inside the validator: an
// unavailable check shows once and a repeated entry of the same value is
// accepted; any other failure keeps blocking.
func TestWithCheck(t *testing.T) {
	ctx := context.Background()
	calls := 0
	down := fmt.Errorf("%w x: offline", ErrCheckUnavailable)
	v := withCheck(validHandle, func(context.Context, string) error { calls++; return down }, ctx)
	if v("") == nil {
		t.Error("the format check still runs first")
	}
	if v("octo") == nil {
		t.Fatal("first entry should show the failure")
	}
	if err := v("octo"); err != nil {
		t.Errorf("an unavailable check must pass on the second entry: %v", err)
	}
	if v("other") == nil || calls != 2 {
		t.Errorf("a different value is checked again (calls %d)", calls)
	}
	bad := errors.New(`no GitHub user "nobody"`)
	v = withCheck(validHandle, func(context.Context, string) error { return bad }, ctx)
	for i := 0; i < 3; i++ {
		if v("nobody") == nil {
			t.Fatalf("entry %d: a definite failure must keep blocking", i+1)
		}
	}
	u := withCheck(validBitwardenURL, func(context.Context, string) error { t.Error("an empty URL needs no check"); return nil }, ctx)
	if u("") != nil {
		t.Error("an empty URL is valid")
	}
}

func TestValidHostname(t *testing.T) {
	for s, ok := range map[string]bool{
		"": true, "box": true, "my-box-2": true, "A1": true,
		"a b": false, "../x": false, "x/y": false, "-x": false, "x_y": false, "x.y": false,
		strings.Repeat("a", 63): true, strings.Repeat("a", 64): false,
	} {
		if got := validHostname(s) == nil; got != ok {
			t.Errorf("validHostname(%q) accepted=%v, want %v", s, got, ok)
		}
	}
}

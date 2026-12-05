package gravatar

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestOptionErrorSentinels checks that each invalid-option error matches both
// its own sentinel and ErrInvalidOption, so a caller can treat every bad
// option alike or tell one kind from another.
func TestOptionErrorSentinels(t *testing.T) {
	cases := []struct {
		opt  Option
		want error
	}{
		{Size(-1), ErrInvalidSize},
		{Size(MaxSize + 1), ErrInvalidSize},
		{MaxRating(Rating("PG")), ErrInvalidRating},
		{MaxRating(Rating("adult")), ErrInvalidRating},
		{Extension("svg"), ErrInvalidExtension},
		{Extension(".jpg"), ErrInvalidExtension}, // a leading dot would double in the path
		{Fallback("initials"), ErrInvalidFallback},
		{Fallback("javascript://a/b"), ErrInvalidFallback},
		{Fallback("https://user:pass@example.com/a.jpg"), ErrInvalidFallback},
		{BaseURL("ftp://example.com/avatar/"), ErrInvalidBaseURL},
		{BaseURL("https://example.com/avatar/?a=1"), ErrInvalidBaseURL},
		// A percent-escape in the path would put the hash in the same path
		// segment on the wire, or be quietly rewritten.
		{BaseURL("https://example.com/a%2F"), ErrInvalidBaseURL},
		{BaseURL("https://example.com/avatar%2F"), ErrInvalidBaseURL},
		{BaseURL("https://example.com/a%20b"), ErrInvalidBaseURL},
		{BaseURL("https://example.com/avatar/#"), ErrInvalidBaseURL},
		// Host syntax: a bracketed IPv4, a hexadecimal and an octal address are
		// not names and not IPv6 literals.
		{BaseURL("https://[127.0.0.1]/avatar/"), ErrInvalidBaseURL},
		{BaseURL("https://0x7f.1/avatar/"), ErrInvalidBaseURL},
		{BaseURL("https://0177.0.0.1/avatar/"), ErrInvalidBaseURL},
		{BaseURL("https://127.1/avatar/"), ErrInvalidBaseURL},
	}
	for _, tc := range cases {
		_, err := New(tc.opt)
		if tc.want == nil {
			if err != nil {
				t.Errorf("New(%v): %v, want no error", tc.opt, err)
			}
			continue
		}
		if !errors.Is(err, tc.want) {
			t.Errorf("New(): err = %v, want %v", err, tc.want)
		}
		if !errors.Is(err, ErrInvalidOption) {
			t.Errorf("New(): err = %v, want it to match ErrInvalidOption too", err)
		}
	}
	// The sentinels are distinct from one another.
	if errors.Is(ErrInvalidSize, ErrInvalidRating) || errors.Is(ErrInvalidFallback, ErrInvalidBaseURL) {
		t.Error("distinct option sentinels match each other")
	}
	// ErrUnknownGroup is not an option error: a missing group is a lookup, not a bad value.
	if errors.Is(ErrUnknownGroup, ErrInvalidOption) {
		t.Error("ErrUnknownGroup matches ErrInvalidOption")
	}
}

// TestErrorsCarryNoCallerString checks that no error repeats a value the
// caller supplied as a string. Such a value can be anything, including the
// hash of an address, and an error ends up in a log.
func TestErrorsCarryNoCallerString(t *testing.T) {
	const marker = "72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab"
	cases := map[string]Option{
		"rating":       MaxRating(Rating(marker)),
		"extension":    Extension(marker),
		"leading dot":  Extension("." + marker),
		"fallback":     Fallback(marker),
		"url fallback": Fallback("https://example.com/" + marker + " with a space.jpg"),
		"port":         BaseURL("https://example.com:" + marker + "/"),
		"userinfo":     BaseURL("https://" + marker + ":x@example.com/"),
	}
	for name, opt := range cases {
		_, err := New(opt)
		assertNoMarker(t, name, err, marker)
	}
	// A group name is checked by a function, not an option.
	assertNoMarker(t, "group name", ValidGroupName(marker+" "+marker), marker)
	assertNoMarker(t, "group name, dot", ValidGroupName(marker+"."+marker), marker)
	// Through With too: an option that fails on a configured value.
	g, _ := New()
	_, err := g.With(Fallback("https://user:" + marker + "@example.com/a.jpg"))
	assertNoMarker(t, "fallback userinfo", err, marker)
}

func assertNoMarker(t *testing.T, name string, err error, marker string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: expected an error", name)
		return
	}
	for _, formatted := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
		if strings.Contains(formatted, marker) {
			t.Errorf("%s: the error carries a caller-supplied string: %q", name, formatted)
		}
	}
}

// TestRequestErrorCategories checks the three request errors: which cause
// gives which, that a client's own timeout counts as a timeout, and that no
// error keeps text from the transport.
func TestRequestErrorCategories(t *testing.T) {
	const digest = "72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab"
	base := context.Background()

	cases := []struct {
		name    string
		err     error
		ctx     context.Context
		want    error
		timeout bool
	}{
		{"cancelled", context.Canceled, cancelledCtx(), ErrRequestCancelled, false},
		{"deadline", context.DeadlineExceeded, base, ErrRequestTimeout, true},
		{"client timeout", &netTimeout{dur: time.Second}, base, ErrRequestTimeout, true},
		{"wrapped client timeout", fmt.Errorf("x: %w", &netTimeout{dur: time.Second}), base, ErrRequestTimeout, true},
		{"dial failed", errors.New("dial tcp: connection refused"), base, ErrRequestFailed, false},
		{"url error with url", &url.Error{Op: "Head", URL: "https://www.gravatar.com/avatar/" + digest, Err: errors.New("x")}, base, ErrRequestFailed, false},
	}
	for _, tc := range cases {
		got := categorizeRequestError(tc.err, tc.ctx, tc.ctx)
		if !errors.Is(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		if tc.timeout != errors.Is(got, context.DeadlineExceeded) && tc.name != "deadline" && tc.name != "client timeout" && tc.name != "wrapped client timeout" {
			t.Errorf("%s: DeadlineExceeded match = %v", tc.name, !tc.timeout)
		}
		for _, formatted := range []string{got.Error(), fmt.Sprintf("%v", got), fmt.Sprintf("%+v", got)} {
			if strings.Contains(formatted, digest) || strings.Contains(formatted, "connection refused") {
				t.Errorf("%s: the error keeps text from the transport: %q", tc.name, formatted)
			}
		}
	}
}

// netTimeout is a client's own timeout error: it reports Timeout() == true
// without wrapping context.DeadlineExceeded.
type netTimeout struct{ dur time.Duration }

func (n *netTimeout) Error() string   { return "net: dial timed out after " + n.dur.String() }
func (n *netTimeout) Timeout() bool   { return true }
func (n *netTimeout) Temporary() bool { return true }

func cancelledCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

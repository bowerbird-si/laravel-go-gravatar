package gravatar

import (
	"errors"
	"testing"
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

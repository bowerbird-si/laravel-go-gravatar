package gravatar

import (
	"strings"
	"testing"
)

// TestEmailValidation pins the email rule against the verdicts of Laravel
// 13.45's `required|email` (egulias/email-validator 4.0.5, RFCValidation), the
// rule PHP's creativeorange/gravatar applies. The cases come from a
// differential run against that PHP code; each difference from it is a
// documented decision, listed under "Differences from PHP" in the README.
func TestEmailValidation(t *testing.T) {
	// Agrees with PHP.
	agreed := map[string]bool{
		"someone@example.com":             true,
		"User.Name+tag@sub.example.co.uk": true,
		"a@b":                             true,
		"a@localhost":                     true,
		"SOMEONE@EXAMPLE.COM":             true,
		"Ünïcödé@Example.com":             true,
		"someone@bücher.example":          true,
		"someone@xn--bcher-kva.example":   true,
		"someone@xn--p1ai":                true,
		"someone@例え.jp":                   true,
		`"a b"@example.com`:               true,
		`""@example.com`:                  true,
		`"a..b"@example.com`:              true,
		`"a\"b"@example.com`:              true,
		`"a@b"@example.com`:               true,
		`"a@b@c"@example.com`:             true,
		`a."b"@example.com`:               true,
		`a.b."c"@example.com`:             true,
		`"a".b@example.com`:               true, // PHP's lexer rejects the forms below
		`"a"."b"@example.com`:             true,
		`a."b".c@example.com`:             true,
		`"a".b."c"@example.com`:           true,
		`"".""@example.com`:               true,
		`"a\\"@example.com`:               true,
		`"😀"@example.com`:                 true, // a quoted emoji: PHP's lexer refuses it
		"a@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + ".com": true,
		"a@b." + strings.Repeat("c", 63):                                        true,
		"a!#$%&'*+-/=?^_`{|}~@example.com":                                      true,
		"a@" + strings.Repeat("b", 63) + ".example.com":                         true,

		"":                                      false,
		"   ":                                   false,
		" someone@example.com":                  false,
		"someone@example.com ":                  false,
		"someone@example.com\t":                 false,
		"someone@example.com\r":                 false,
		"someone@example.com\n":                 false,
		"not-an-email":                          false,
		"@example.com":                          false,
		"someone@":                              false,
		"someone@@example.com":                  false,
		"a@b@example.com":                       false,
		".someone@example.com":                  false,
		"someone.@example.com":                  false,
		"some..one@example.com":                 false,
		"someone@.example.com":                  false,
		"someone@example..com":                  false,
		"someone@example.com.":                  false,
		"someone@-example.com":                  false,
		"someone@example-.com":                  false,
		"Taylor <taylor@example.com>":           false,
		`"unclosed@example.com`:                 false,
		`"a"b"@example.com`:                     false,
		`a@"b"@example.com`:                     false,
		`ab"cd"@example.com`:                    false, // a quoted string glued to an atom
		`a.b"c"@example.com`:                    false,
		"\"a\\\tb\"@example.com":                false, // PHP accepts an escaped tab inside quotes.
		"a\u0085b@example.com":                  false,
		`a""@example.com`:                       false, // PHP's lexer lets this one through
		"someone@ab--cd.example":                false, // a hyphen in positions 3 and 4: IDNA refuses it, PHP takes it
		"a@example.com\u2003":                   false, // an em space after the address: PHP takes it
		"a@" + strings.Repeat("b", 64) + ".com": false,
		"someone@😀.com":                         false,
		"someone@example.com\u200b":             false, // zero-width space
		"a@b_c.com":                             false,
		"a@example.com\u00a0":                   false, // PHP accepts these three
		"\u00a0a@example.com":                   false,
		"\u3000a@example.com":                   false,
		"a@b.com\x00":                           false,
		"a\x1bb@example.com":                    false,
		"a\x7fb@example.com":                    false,
		"a\rb@example.com":                      false, // these fail in PHP too
		"a\nb@example.com":                      false,
		"a\x07b@example.com":                    false,
		"a\x01b@example.com":                    false,
		"a\x0bb@example.com":                    false,
		"a@exam\x00ple.com":                     false,
		"someone@xn--a.example":                 false,
		"someone@xn--a-b-c":                     false,
		`"a b"@`:                                false,
		`"@example.com`:                         false,
	}
	for email, want := range agreed {
		if got := validEmail(email); got != want {
			t.Errorf("validEmail(%q) = %v, PHP says %v", email, got, want)
		}
	}

	// This port is stricter than PHP. PHP's validator accepts these because
	// its parser finds no error, although no mail system does.
	stricter := []string{
		"a@[127.0.0.1]",
		"a@[IPv6:::1]",
		"a@[]",
		"a(comment)@example.com",
		"(a)(b)@example.com",
		"a@exam(ple).com",
		"a @example.com",
		"a\t@example.com",
		"a@b .com",
		`a\@example.com`,
		`a\"@example.com`,
		"a\x00b@example.com",
		"someone@ex\x00ample.com",
		"\"\x00\"@example.com",
		"someone@example。com",
		"someone@example｡com",
		"someone１@example.com",
		"someone@bu\u0301cher.example",
	}
	for _, email := range stricter {
		if validEmail(email) {
			t.Errorf("validEmail(%q) = true, want false: a documented difference from PHP", email)
		}
	}

	// This port fixes a bug in PHP's validator. egulias/EmailValidator#417
	// rejects a valid 63-byte domain label when another 63-byte label follows.
	// https://github.com/egulias/EmailValidator/issues/417
	for _, email := range []string{
		"a@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + ".com",
		"a@" + strings.Repeat("b", 63) + ".b." + strings.Repeat("c", 63) + ".com",
	} {
		if !validEmail(email) {
			t.Errorf("validEmail(%q...) = false, want true: valid DNS name", email[:12])
		}
	}

	// This port follows RFC 5322 where PHP's lexer rejects a legal quoted
	// string: a quoted atom that is not first and not last, and a quoted
	// backslash. A quoted string still has to start an atom, so it follows a
	// dot or begins the local part.
	for _, email := range []string{`"a".b@example.com`, `"a"."b"@example.com`, `"..".a@example.com`, `"just\\"@example.com`} {
		if !validEmail(email) {
			t.Errorf("validEmail(%q) = false, want true: RFC 5322 quoted string", email)
		}
	}
}

// TestEmailLengthBoundaries pins the length rules. The address is at most
// 254 bytes, the domain at most 253 ASCII bytes, and each label at most 63
// bytes measured on its punycode form.
func TestEmailLengthBoundaries(t *testing.T) {
	// 59 + 1 + 60 + 1 + 60 + 1 + 60 + 12 = 254 bytes: exactly at the limit.
	atLimit := strings.Repeat("a", 59) + "@" + strings.Repeat("b", 60) + "." + strings.Repeat("c", 60) + "." + strings.Repeat("d", 60) + ".example.com"
	if len(atLimit) != 254 {
		t.Fatalf("fixture is %d bytes, want 254", len(atLimit))
	}
	cases := []struct {
		email string
		want  bool
		why   string
	}{
		{atLimit, true, "254 bytes is allowed"},
		{atLimit + "y", false, "255 bytes is over the address limit"},
		{"a@" + strings.Repeat("b", 63) + ".com", true, "a 63-byte label is allowed"},
		{"a@" + strings.Repeat("b", 64) + ".com", false, "a 64-byte label is too long"},
		{"a@" + strings.Repeat("日", 57) + ".com", true, "a non-ASCII label is measured on its punycode form"},
		{"a@" + strings.Repeat("日", 58) + ".com", false, "58 CJK characters are 64 bytes in punycode"},
	}
	for _, tc := range cases {
		if got := validEmail(tc.email); got != tc.want {
			t.Errorf("validEmail(%d bytes) = %v, want %v: %s", len(tc.email), got, tc.want, tc.why)
		}
	}

	// A 253-byte domain cannot fit in a 254-byte address with any local part,
	// so the domain's own limit is checked on the domain alone.
	domain := strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 63) + "." + strings.Repeat("e", 57) + ".com"
	if len(domain) != 253 {
		t.Fatalf("domain fixture is %d bytes, want 253", len(domain))
	}
	if !validDomain(domain) {
		t.Error("validDomain(253-byte domain) = false, want true")
	}
	if validDomain(domain + "x") {
		t.Error("validDomain(254-byte domain) = true, want false")
	}
}

func TestNormalizeEmail(t *testing.T) {
	cases := map[string]string{
		"  User@Example.COM  ":         "user@example.com",
		"User@Example.COM":             "user@example.com",
		"\x0Buser@example.com\x0B":     "user@example.com",
		"\x00user@example.com\x00":     "user@example.com",
		"Ünïcödé@Example.com":          "Ünïcödé@example.com",
		"\u00a0user@example.com\u00a0": "\u00a0user@example.com\u00a0", // not in PHP's trim set
	}
	for in, want := range cases {
		if got := normalizeEmail(in); got != want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

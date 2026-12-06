package gravatar

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// PHP trim()'s default character mask: space, tab, newline, carriage return,
// NUL and vertical tab.
const phpTrimCutset = " \t\n\r\x00\x0b"

const (
	// Laravel's email rule rejects any address longer than 254 bytes.
	maxEmailBytes = 254
	// The largest domain name, in ASCII (punycode) form.
	maxDomainBytes = 253
)

// domainASCII converts an internationalized domain to its DNS name the way a
// resolver looks it up: case-folded, normalized, and punycode-encoded. Its
// validation rejects empty labels, labels over 63 bytes, a hyphen at a label's
// edge, and names over 253 bytes.
var domainASCII = idna.New(
	idna.MapForLookup(),
	idna.StrictDomainName(true),
	idna.ValidateLabels(true),
	idna.VerifyDNSLength(true),
	idna.BidiRule(),
)

// normalizeEmail matches PHP's strtolower(trim($email)): trims only PHP's
// default mask and lowercases ASCII letters only, as PHP 8's strtolower does.
func normalizeEmail(email string) string {
	return asciiLower(strings.Trim(email, phpTrimCutset))
}

// asciiLower lowercases ASCII 'A'-'Z' only, leaving every other byte as is.
// It returns s unchanged (no allocation) when nothing needs lowercasing.
func asciiLower(s string) string {
	for i := range len(s) {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			var b strings.Builder
			b.Grow(len(s))
			b.WriteString(s[:i])
			for j := i; j < len(s); j++ {
				if c := s[j]; c >= 'A' && c <= 'Z' {
					b.WriteByte(c + ('a' - 'A'))
				} else {
					b.WriteByte(c)
				}
			}
			return b.String()
		}
	}
	return s
}

// validEmail reports whether text passes the email check PHP's
// creativeorange/gravatar applies before hashing (Laravel's `required|email`
// rule). It validates the original text; trimming and lowercasing happen only
// when hashing.
//
// The rule is a deliberate subset of what the mail standards allow, and it differs
// from PHP in both directions. It is narrower than SMTP in two ways that matter to
// a real address: it refuses domain literals, such as a@[127.0.0.1], which SMTP
// delivers to, and any character outside ASCII letters, digits, hyphens and dots,
// which SMTPUTF8 permits (non-ASCII letters are taken).
//
// Narrower than PHP, which lets these through because its parser finds no error:
//
//   - NUL bytes and other control characters;
//   - comments, such as a(b)c@example.com;
//   - backslash escapes outside a quoted string;
//   - a quoted string glued to an unquoted atom, such as ab"cd"@example.com and
//     a""@example.com, the last the one glued form PHP accepts;
//   - some whitespace around the address: a no-break space or an ideographic
//     space, which PHP accepts. An ASCII space or tab fails in both.
//
// Wider than PHP, whose lexer cannot parse these forms that RFC 5322 allows:
//
//   - a quoted string anywhere among the atoms, so long as it starts one, as in
//     "a".b@example.com;
//   - a quoted string ending in an escaped backslash;
//   - a 63-byte domain label that follows another, which PHP rejects for a bug
//     (egulias/EmailValidator#417).
//
// "Differences from PHP" in the README lists all of these.
//
// The rules: valid UTF-8; at most 254 bytes; no control characters; a local
// part and a domain separated by the first '@' outside quotes; a local part
// of dot-separated atoms, each either atext or a quoted string, which may
// contain '@' and '.'; a domain name as DNS defines it. Non-ASCII letters are
// accepted in both parts, as PHP does, and the address length is measured in
// bytes.
func validEmail(text string) bool {
	if text == "" || len(text) > maxEmailBytes || !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if isControl(r) {
			return false
		}
	}
	at, ok := localPartEnd(text)
	return ok && validDomain(text[at+1:])
}

// localPartEnd parses the local part of text and returns the index of the '@'
// that ends it. ok is false when the local part is malformed, when the
// address has no '@', or when a second '@' follows outside quotes.
//
// The local part is dot-separated atoms. An atom is a run of atext or one
// quoted string, and a quoted string only starts an atom: it begins the local
// part or follows a dot. So a."b" is an address, while ab"cd" and a.b"c" are
// not, since an atom cannot be half unquoted and half quoted.
func localPartEnd(text string) (int, bool) {
	for i := 0; i < len(text); {
		switch c := text[i]; {
		case c == '@':
			if i == 0 || i == len(text)-1 || strings.ContainsRune(text[i+1:], '@') {
				return 0, false
			}
			return i, true
		case c == '.':
			if i == 0 || text[i-1] == '.' || i == len(text)-1 || text[i+1] == '@' {
				return 0, false
			}
			i++
		case c == '"':
			if i > 0 && text[i-1] != '.' {
				return 0, false // a quoted string must start an atom
			}
			end := closingQuote(text, i)
			if end < 0 || !validQuotedString(text[i+1:end]) {
				return 0, false
			}
			i = end + 1
			// A quoted atom must be followed by a dot or the '@'.
			if i < len(text) && text[i] != '.' && text[i] != '@' {
				return 0, false
			}
		default:
			r, size := utf8.DecodeRuneInString(text[i:])
			if !isAtext(r) {
				return 0, false
			}
			i += size
		}
	}
	return 0, false
}

// closingQuote returns the index of the double quote that closes the quoted
// string opening at text[start], or -1 when there is none.
func closingQuote(text string, start int) int {
	for i := start + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || unicode.IsControl(r)
}

// validQuotedString accepts text without a control character or an unescaped
// double quote; a backslash escapes the next character.
func validQuotedString(inner string) bool {
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '\\':
			i++
			if i == len(inner) || isControl(rune(inner[i])) {
				return false
			}
		case '"':
			return false
		}
	}
	return true
}

// validDomain accepts a domain whose every rune is an ASCII letter, digit,
// hyphen, or dot, or a non-ASCII letter, and whose DNS name is valid and at
// most maxDomainBytes bytes.
//
// The address is hashed as typed, so nothing may be silently mapped to
// something else on the way to its DNS name. Limiting the runes already
// rejects emoji, format characters, fullwidth text, combining marks, and the
// fullwidth dot alternatives. For a domain with non-ASCII letters, which IDNA
// may map in more ways than case folding, the name is decoded back from its
// ASCII form and must match the input ignoring case. ASCII domains, including
// names written in punycode, need only the DNS checks themselves.
func validDomain(domain string) bool {
	if domain == "" || strings.HasSuffix(domain, ".") {
		return false
	}
	international := false
	for _, r := range domain {
		if !isLetterOrDigit(r) && r != '.' && r != '-' {
			return false
		}
		international = international || r >= utf8.RuneSelf
	}
	ascii, err := domainASCII.ToASCII(domain)
	if err != nil || ascii == "" || len(ascii) > maxDomainBytes {
		return false
	}
	if !international {
		return true
	}
	decoded, err := domainASCII.ToUnicode(ascii)
	return err == nil && strings.EqualFold(decoded, domain)
}

// isLetterOrDigit matches ASCII letters and digits plus non-ASCII letters.
func isLetterOrDigit(r rune) bool {
	if r < utf8.RuneSelf {
		return isASCIIAlnum(byte(r))
	}
	return unicode.IsLetter(r)
}

// isAtext matches RFC 5322 atext: ASCII letters, digits, and the specials,
// plus non-ASCII letters.
func isAtext(r rune) bool {
	if r < utf8.RuneSelf {
		return isASCIIAlnum(byte(r)) || strings.ContainsRune("!#$%&'*+-/=?^_`{|}~", r)
	}
	return unicode.IsLetter(r)
}

func isASCIIAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

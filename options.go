package gravatar

import (
	"crypto/md5" //nolint:gosec // Probes whether MD5 may run; it hashes a constant.
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const maxFallbackURLLen = 2048

// Option configures a [Gravatar]. Construct options using the package's option
// functions. Option is deliberately non-comparable. A zero Option is invalid.
type Option struct {
	apply func(*config) error
}

// Size sets the avatar pixel dimension (PHP size, s query parameter).
// Passing 0 omits the s parameter; otherwise px must be in [MinSize, MaxSize].
func Size(px int) Option {
	return Option{apply: func(cfg *config) error {
		if px == 0 {
			cfg.size = 0
			return nil
		}
		if px < MinSize || px > MaxSize {
			return fmt.Errorf("%w %d: must be 0 or between %d and %d", ErrInvalidSize, px, MinSize, MaxSize)
		}
		cfg.size = px
		return nil
	}}
}

// Fallback sets the default image shown when an address has no avatar (PHP
// fallback, the d query parameter).
//
// It accepts a named Gravatar default image ("mp", "identicon", "monsterid",
// "wavatar", "retro", "robohash", "blank"; "mm" is normalised to "mp", as
// PHP's fallback() does), "404" to get a not-found response instead of an
// image, or an http or https URL of your own with a host and a path, no
// userinfo, no whitespace or control characters, and at most 2048 bytes.
// Anything else, including "", is [ErrInvalidFallback]; use [NoFallback] to
// leave the parameter out.
//
// Gravatar fetches a URL fallback itself, so it has to be reachable from the
// public internet.
func Fallback(value string) Option {
	return Option{apply: func(cfg *config) error {
		normalized, err := validateFallback(value)
		if err != nil {
			return err
		}
		cfg.encodedFallback = phpURLEncode(normalized)
		return nil
	}}
}

// NoFallback leaves the d parameter out, so Gravatar shows its own default
// image. PHP omits the parameter when the configured fallback is empty.
func NoFallback() Option {
	return Option{apply: func(cfg *config) error {
		cfg.encodedFallback = ""
		return nil
	}}
}

// Secure selects [SecureBaseURL] when on is true and [PublicBaseURL] when
// false (PHP secure). The last base-setting option ([Secure] or [BaseURL])
// wins.
func Secure(on bool) Option {
	return Option{apply: func(cfg *config) error {
		if on {
			cfg.baseURL = SecureBaseURL
		} else {
			cfg.baseURL = PublicBaseURL
		}
		return nil
	}}
}

// BaseURL sets a custom absolute http or https avatar base URL, for example a
// mirror or local test server. A trailing "/" is added if missing.
//
// The path is a prefix written out in full: it may contain no percent-escape,
// so write the characters rather than encoding them. BaseURL also rejects
// userinfo, opaque forms, query strings and fragments, and invalid hosts or
// ports. It accepts an internal address, such as a loopback or intranet one:
// it chooses where the existence probe goes, so treat it as trusted
// application configuration and never set it from a request.
//
// An IPv4 address must be written without the root dot: "127.0.0.1." is
// refused with [ErrInvalidBaseURL]. Go does not resolve that spelling as an
// address, and an HTTP client matches NO_PROXY, TLS and its proxy against the
// host as written. A name may keep its root dot, as "example.com.".
func BaseURL(u string) Option {
	return Option{apply: func(cfg *config) error {
		normalized, err := validateBaseURL(u)
		if err != nil {
			return err
		}
		cfg.baseURL = normalized
		return nil
	}}
}

// MaxRating sets the maximum content rating (PHP maximumRating, r query
// parameter). It must be exactly "g", "pg", "r", or "x": like PHP, the
// comparison is case-sensitive, so "PG" is an error rather than being
// normalised. Passing "" omits the r parameter.
func MaxRating(r Rating) Option {
	return Option{apply: func(cfg *config) error {
		switch r {
		case "":
			cfg.rating = ""
			return nil
		case RatingG, RatingPG, RatingR, RatingX:
			cfg.rating = r
			return nil
		default:
			return fmt.Errorf("%w: must be g, pg, r, or x", ErrInvalidRating)
		}
	}}
}

// ForceDefault sets whether Gravatar always returns the default image
// (PHP forceDefault, forcedefault=y).
func ForceDefault(on bool) Option {
	return Option{apply: func(cfg *config) error {
		cfg.forceDefault = on
		return nil
	}}
}

// Extension sets the file extension appended after the email hash (PHP
// forceExtension). It accepts jpg, jpeg, png, gif, or webp in any case and
// writes them in lower case. Give the extension without a leading dot: ".png"
// is [ErrInvalidExtension], because PHP would add a second one to the path.
// Passing "" omits the extension.
func Extension(ext string) Option {
	return Option{apply: func(cfg *config) error {
		normalized, err := validateExtension(ext)
		if err != nil {
			return err
		}
		cfg.extension = normalized
		return nil
	}}
}

// HashAlgorithm selects the hash algorithm used for the normalized email
// address ([SHA256] by default, or [MD5] for legacy callers).
//
// MD5 is refused with [ErrInvalidOption] when the Go runtime does not allow
// it, as under GODEBUG=fips140=only. The check is made here, when the option
// is applied, so that a Gravatar built with MD5 can hash without panicking.
func HashAlgorithm(a Algorithm) Option {
	return Option{apply: func(cfg *config) error {
		switch a {
		case SHA256:
			cfg.algorithm = a
			return nil
		case MD5:
			if !md5Available() {
				return fmt.Errorf("%w: MD5 is not allowed by this Go runtime's FIPS settings", ErrInvalidOption)
			}
			cfg.algorithm = a
			return nil
		default:
			return fmt.Errorf("%w: unsupported hash algorithm", ErrInvalidOption)
		}
	}}
}

// md5Available reports whether crypto/md5 can run. Under
// GODEBUG=fips140=only it panics on first use, so it is tried once on a
// constant and the panic is recovered.
func md5Available() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	md5.Sum([]byte("gravatar"))
	return true
}

// HTTPClient sets the [Doer] used by [Gravatar.Exists]. Nil or typed-nil
// values return [ErrInvalidOption]. Supplied clients must be safe for
// concurrent use.
//
// A supplied client sets its own request policy, and the package's controls
// do not reach inside it: it may follow redirects, retry, or ignore the
// context that [Timeout] cancels. It also receives the full request URL,
// which contains the hash of the address, so a client that logs its
// requests records that hash. The three request errors still keep the hash
// out of what Exists returns. See [Doer] for body ownership, including
// wrappers that forward to an *http.Client.
func HTTPClient(d Doer) Option {
	return Option{apply: func(cfg *config) error {
		if isNilDoer(d) {
			return fmt.Errorf("%w: nil HTTP client", ErrInvalidOption)
		}
		cfg.client = d
		return nil
	}}
}

// Timeout sets the per-call timeout applied by [Gravatar.Exists] when ctx does
// not already have an earlier deadline. Passing 0 disables the per-call
// context timeout while keeping any underlying client or transport limits.
// Negative durations return [ErrInvalidOption].
func Timeout(d time.Duration) Option {
	return Option{apply: func(cfg *config) error {
		if d < 0 {
			return fmt.Errorf("%w: negative timeout", ErrInvalidOption)
		}
		cfg.timeout = d
		return nil
	}}
}

func isNilDoer(d Doer) bool {
	if d == nil {
		return true
	}
	v := reflect.ValueOf(d)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func validateExtension(ext string) (string, error) {
	if ext == "" {
		return "", nil
	}
	if strings.HasPrefix(ext, ".") {
		return "", fmt.Errorf("%w: give the extension without a leading dot", ErrInvalidExtension)
	}
	lower := asciiLower(ext)
	switch lower {
	case "jpg", "jpeg", "png", "gif", "webp":
		return lower, nil
	default:
		return "", fmt.Errorf("%w: must be jpg, jpeg, png, gif, or webp", ErrInvalidExtension)
	}
}

func validateFallback(value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("%w: empty; use NoFallback to leave the parameter out", ErrInvalidFallback)
	}
	if value == "mm" {
		return FallbackMysteryPerson, nil
	}
	switch value {
	case FallbackMysteryPerson, FallbackIdenticon, FallbackMonsterID,
		FallbackWavatar, FallbackRetro, FallbackRobohash, FallbackBlank, FallbackNotFound:
		return value, nil
	}
	if err := validateFallbackURL(value); err != nil {
		return "", err
	}
	return value, nil
}

func validateFallbackURL(raw string) error {
	if len(raw) > maxFallbackURLLen {
		return fmt.Errorf("%w: fallback URL exceeds %d bytes", ErrInvalidFallback, maxFallbackURLLen)
	}
	if hasForbiddenURLChars(raw) {
		return fmt.Errorf("%w: fallback URL contains whitespace, a control character, or a backslash", ErrInvalidFallback)
	}
	// PHP's filter accepts ASCII URLs only. A non-ASCII character has to be
	// percent-encoded, as it would be in the request Gravatar makes.
	for i := range len(raw) {
		if raw[i] > unicode.MaxASCII {
			return fmt.Errorf("%w: fallback URL must be ASCII; percent-encode it", ErrInvalidFallback)
		}
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return fmt.Errorf("%w: neither a default image nor a URL", ErrInvalidFallback)
	}
	lowerScheme := asciiLower(scheme)
	if lowerScheme != "http" && lowerScheme != "https" {
		return fmt.Errorf("%w: fallback URL scheme must be http or https", ErrInvalidFallback)
	}
	if !strings.Contains(rest, "/") {
		return fmt.Errorf("%w: fallback URL must include a path", ErrInvalidFallback)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: malformed URL", ErrInvalidFallback)
	}
	if parsed.Opaque != "" || parsed.User != nil {
		return fmt.Errorf("%w: fallback URL must not include userinfo or opaque form", ErrInvalidFallback)
	}
	if err := validateHostPort(parsed, ErrInvalidFallback); err != nil {
		return err
	}
	if parsed.Path == "" {
		return fmt.Errorf("%w: fallback URL must include a path", ErrInvalidFallback)
	}
	return nil
}

func validateBaseURL(raw string) (string, error) {
	if raw == "" || hasForbiddenURLChars(raw) {
		return "", fmt.Errorf("%w: empty or contains invalid characters", ErrInvalidBaseURL)
	}
	// ASCII only, as for a fallback URL: a character outside it would be
	// percent-encoded on the way out, and the path may hold no escape.
	for i := range len(raw) {
		if raw[i] > unicode.MaxASCII {
			return "", fmt.Errorf("%w: must be ASCII; percent-encoding is not allowed in it", ErrInvalidBaseURL)
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: malformed URL", ErrInvalidBaseURL)
	}
	lowerScheme := asciiLower(parsed.Scheme)
	if lowerScheme != "http" && lowerScheme != "https" {
		return "", fmt.Errorf("%w: base URL scheme must be http or https", ErrInvalidBaseURL)
	}
	if parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(raw, "#") {
		return "", fmt.Errorf("%w: base URL must not contain userinfo, query, fragment, or opaque form", ErrInvalidBaseURL)
	}
	if err := validateHostPort(parsed, ErrInvalidBaseURL); err != nil {
		return "", err
	}
	// An IPv4 address may not be written with the root dot here. Go does not
	// resolve "192.168.0.1." as an address, and every part of an HTTP client
	// treats the written host as a string: NO_PROXY is matched against it, TLS
	// takes its name from it, and a proxy is chosen by it. Rewriting the
	// address would break a rule written for the dotted form, and leaving it
	// would break a rule written for the plain one. So the spelling is
	// refused, and the address is written without the dot. A fallback URL keeps
	// the dot: Gravatar fetches that, not this package.
	if host := parsed.Hostname(); strings.HasSuffix(host, ".") {
		if ip := net.ParseIP(strings.TrimSuffix(host, ".")); ip != nil && ip.To4() != nil {
			return "", fmt.Errorf("%w: write an IPv4 address without the root dot", ErrInvalidBaseURL)
		}
	}
	// The path is a prefix written out in full, so it may hold no
	// percent-escape. This is checked on the input as written: url.Parse has
	// already decoded "a%2F" into Path by now, and an escaped slash would
	// otherwise put the hash in the same path segment on the wire,
	// "/a%2F<hash>", so the mirror would see another path than the one
	// configured, or the escape would be quietly rewritten.
	if strings.Contains(raw, "%") {
		return "", fmt.Errorf("%w: percent-encode nothing in the path; write the characters", ErrInvalidBaseURL)
	}
	parsed.Scheme = lowerScheme
	if parsed.Path == "" {
		parsed.Path = "/"
	} else if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	parsed.RawPath = "" // the path is plain, so it needs no separate escaped form
	return parsed.String(), nil
}

// validateHostPort checks the host and port of parsed. invalid is the sentinel
// the caller reports: a host problem is a fallback problem or a base URL
// problem depending on which option supplied the URL.
func validateHostPort(parsed *url.URL, invalid error) error {
	if parsed.Host == "" || strings.HasSuffix(parsed.Host, ":") {
		return fmt.Errorf("%w: host is empty or port is empty", invalid)
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("%w: hostname is empty", invalid)
	}
	if port := parsed.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%w: the port is not between 1 and 65535", invalid)
		}
	}
	if strings.HasPrefix(parsed.Host, "[") {
		// A bracketed host is "[<IPv6>]" or "[<IPv6>]:<port>", so it ends
		// with "]" or has "]:" before its port.
		if net.ParseIP(host) == nil || !(strings.HasSuffix(parsed.Host, "]") || strings.Contains(parsed.Host, "]:")) {
			return fmt.Errorf("%w: invalid IP literal host", invalid)
		}
		return nil
	}
	// A colon belongs in a host only inside brackets. url.Parse refuses an
	// authority such as "0::A" before this rule runs, but the rule does not
	// rely on that: a host with a colon in it is not a name.
	if strings.Contains(host, ":") {
		return fmt.Errorf("%w: a colon in a host needs brackets", invalid)
	}
	// A dotted-decimal IPv4 address, with or without the trailing root dot
	// that a fully qualified name may carry, so "192.168.0.1." is accepted
	// like "example.com.". A base URL refuses that spelling after this rule;
	// a fallback URL keeps it, because Gravatar fetches it.
	if ip := strings.TrimSuffix(host, "."); net.ParseIP(ip) != nil && strings.Count(ip, ".") == 3 {
		return nil
	}
	if !validURLHost(host) {
		return fmt.Errorf("%w: invalid hostname", invalid)
	}
	return nil
}

// validURLHost reports whether host is a DNS name. A host is one of three
// things: a bracketed IPv6 literal, an IPv4 address in dotted-decimal
// notation, or a DNS name. The caller has already settled the first two, so
// this decides the third.
//
// A DNS name is dot-separated ASCII labels of letters, digits and hyphens,
// none starting or ending with a hyphen, at most 63 bytes each and 253 in
// all. A trailing dot, the fully qualified form, is allowed.
//
// The name must not end in a number: the WHATWG URL standard's host parser
// turns any such host into an IPv4 address, so a browser would read
// "0x7f000001" or "2130706433" as loopback while a resolver that follows
// the DNS reads it as a name. Two readers would not agree on what the host
// addresses, so it is refused. The rule is the standard's own "ends in a
// number" checker, which asks only about the last label: all decimal digits
// ("2130706433", "0177.0.0.1"), or "0x" or "0X" followed by zero or more
// hexadecimal digits ("0x7f000001", and "0x" alone, which is 0.0.0.0).
// Nothing else is a number to it, so "deadbeef" and "7f000001" are names and
// are accepted, as they are by every parser.
func validURLHost(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			if c := label[i]; !isHostByte(c) {
				return false
			}
		}
	}
	return !endsInNumber(labels[len(labels)-1])
}

// isHostByte reports whether c may appear in a DNS label.
func isHostByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}

// endsInNumber reports whether the last label of a host makes the WHATWG URL
// standard read the whole host as an IPv4 address: a label of ASCII digits
// only, or "0x" or "0X" followed by zero or more hexadecimal digits.
func endsInNumber(last string) bool {
	if last == "" {
		return false
	}
	digits := true
	for i := range len(last) {
		if c := last[i]; c < '0' || c > '9' {
			digits = false
			break
		}
	}
	if digits {
		return true
	}
	// "0x" or "0X" and then zero or more hexadecimal digits: an empty rest
	// counts, since "0x" alone is the address 0.0.0.0 to a browser.
	if len(last) < 2 || last[0] != '0' || last[1] != 'x' && last[1] != 'X' {
		return false
	}
	for i := 2; i < len(last); i++ {
		if !isHexDigit(last[i]) {
			return false
		}
	}
	return true
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hasForbiddenURLChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == '\\' {
			return true
		}
	}
	return false
}

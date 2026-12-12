package gravatar

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// The fuzz targets feed untrusted input to each parser in the package. Their
// seeds are the inputs that showed a real defect, so a regression is caught
// before the fuzzer rediscovers it. Go stores the corpus next to this file,
// under testdata/fuzz/<Target>.

// Addresses the rule must accept. Without them a validator that refused
// everything would pass the fuzz target.
var mustAccept = []string{
	"someone@example.com", "Someone@Example.COM", "a@b", "a@bc", "user@localhost",
	"User.Name+tag@sub.example.co.uk", "a.b.c@example.com",
	`"a b"@example.com`, `""@example.com`, `"a@b"@example.com`, `"a\"b"@example.com`, `a."b"@example.com`,
	"a!#$%&'*+-/=?^_`{|}~@example.com", "Ünïcödé@Example.com", "someone@bücher.example",
	"someone@xn--bcher-kva.example", "someone@例え.jp",
	"a@" + strings.Repeat("b", 63) + ".com",
	"a@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + ".com",
	strings.Repeat("a", 59) + "@" + strings.Repeat("b", 60) + "." + strings.Repeat("c", 60) + "." + strings.Repeat("d", 60) + ".example.com",
}

// FuzzValidEmail checks the email rule against invariants written from the
// rule itself, not from its helpers, so a validator that refused everything
// or accepted anything would fail. Every accepted address must also build a
// URL whose path holds the hash of the normalised address and nothing else.
func FuzzValidEmail(f *testing.F) {
	for _, email := range mustAccept {
		if !validEmail(email) {
			f.Fatalf("the rule must accept %q", email)
		}
	}
	for _, email := range mustAccept {
		f.Add(email)
	}
	for _, seed := range []string{
		"", "a", "@", "a@", "@b", "a@b@c",
		"ab\"cd\"@example.com", "a.b\"c\"@example.com", "a\"\"@example.com",
		"\"a\"b\"@example.com", "\"a\".b@example.com", "\"", "\"\"", "\"\"a@example.com", "a@\"b\"@example.com",
		"a@b.c\x00", "a\x1bb@example.com", "a @example.com", "a@[127.0.0.1]", "a(comment)@b.c",
		"someone@example。com", "１２３@example.com", "\uff1a@example.com",
		"someone@😀.com", "a@b_c.com", ".a@b.c", "a.@b.c", "a..b@c.d", "a@.b.c", "a@b..c", "a@b.c.",
		"a@-b.c", "a@b-.c", "a@" + strings.Repeat("b", 64) + ".com",
		"\xff\xfe", "a@\xc3.com", "a\rb@example.com", "a@b.com\u2028",
		strings.Repeat("a", 255) + "@b.c", strings.Repeat("a", 64) + "@" + strings.Repeat("b", 190) + ".c",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, email string) {
		wantValid := emailOracle(email)
		raw, err := (Gravatar{}).URL(email)
		if got := validEmail(email); got != wantValid {
			t.Fatalf("validEmail(%q) = %v, want %v", email, got, wantValid)
		}
		if !wantValid {
			if !errors.Is(err, ErrInvalidEmail) || raw != "" {
				t.Fatalf("URL(%q) = %q, %v; want ErrInvalidEmail", email, raw, err)
			}
			return
		}
		normalized := strings.Map(func(r rune) rune {
			if 'A' <= r && r <= 'Z' {
				return r + 32
			}
			return r
		}, strings.Trim(email, " \x00\x09\x0a\x0b\x0d"))
		hash := sha256Hex(normalized)
		if got, err := (Gravatar{}).Hash(email); err != nil || got != hash {
			t.Fatalf("Hash(%q) = %q, %v; want %q", email, got, err, hash)
		}
		want := "https://www.gravatar.com/avatar/" + hash + ".jpg?s=80&d=mp&r=g"
		if err != nil || raw != want {
			t.Fatalf("URL(%q) = %q, %v; want %q", email, raw, err, want)
		}
	})
}

// The local-part grammar is expressed as a regular expression. IDNA supplies
// the Unicode tables; the oracle checks the A-label lengths separately.
const atom = `(?:"(?:[^"\\]|\\.)*"|[\p{L}0-9!#$%&'*+/=?^_\x60{|}~-]+)`

var emailGrammar = regexp.MustCompile(`\A` + atom + `(?:\.` + atom + `)*@([\p{L}0-9.-]+)\z`)
var oracleIDNA = idna.New(idna.MapForLookup(), idna.StrictDomainName(true), idna.ValidateLabels(true), idna.BidiRule())

func emailOracle(email string) bool {
	if len(email) > 254 || !utf8.ValidString(email) || strings.ContainsFunc(email, unicode.IsControl) {
		return false
	}
	parts := emailGrammar.FindStringSubmatch(email)
	if parts == nil {
		return false
	}
	domain := parts[1]
	ascii, err := oracleIDNA.ToASCII(domain)
	if err != nil || len(ascii) > 253 {
		return false
	}
	for label := range strings.SplitSeq(ascii, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
	}
	if strings.ContainsFunc(domain, func(r rune) bool { return r > 127 }) {
		decoded, err := oracleIDNA.ToUnicode(ascii)
		return err == nil && strings.EqualFold(decoded, domain)
	}
	return true
}

// sha256Hex is the hash the URL must carry, computed here with the standard
// library so the check does not rely on the package's own hash helper.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// FuzzFallbackURL checks that the fallback check accepts no URL with a scheme
// other than http and https, with user information, or with a character that
// could end the value in the query string.
func FuzzFallbackURL(f *testing.F) {
	for _, seed := range []string{
		"", "mp", "mm", "404", "initials", "https://example.com/images/avatar.jpg",
		"https://example.com/", "http://example.com/", "HTTPS://Example.COM/Avatar.PNG",
		"javascript://a/b", "file:///etc/passwd", "ftp://example.com/a.jpg", "mailto:a@b.c/d",
		"https://user:pass@example.com/avatar.png", "https://example.com/%zz.png",
		"https://example.com/a b.jpg", "https://example.com/a.jpg\n", "https://example.com?a=/b",
		"https://example.com:65536/a.jpg", "https://.example.com/a.jpg", "https://exa_mple.com/a.jpg",
		"https://999.999.999.999/a.jpg", "https://example.com./a.jpg", "https://xn--e28h/a.png",
		"https://example.com/ünïcödé.jpg", "https://example.com/a.jpg&d=404", "https://example.com/a.jpg#x",
		"http://[::1]:8080/avatar.png", "//example.com/a.jpg", "https:///a.jpg", "https://example.com\\@evil.com/a.jpg",
		"https://" + strings.Repeat("a", 2048), "https://exa\tmple.com/a.jpg",
	} {
		f.Add(seed)
	}
	// Values the rule must accept, so a validator that refused everything would fail.
	for _, value := range []string{
		"mp", "mm", "identicon", "monsterid", "wavatar", "retro", "robohash", "blank", "404",
		"https://example.com/images/avatar.jpg", "http://example.com/", "HTTPS://Example.COM/Avatar.PNG",
		"https://example.com/", "https://example.com/a%20b.jpg", "http://[::1]:8080/avatar.png",
		"https://example.com./a.jpg", "https://xn--e28h/a.png", "https://example.com/avatar.png?v=1&x=2#top",
	} {
		if _, err := validateFallback(value); err != nil {
			f.Fatalf("the rule must accept %q: %v", value, err)
		}
	}
	f.Fuzz(func(t *testing.T, value string) {
		got, err := validateFallback(value)
		want := value
		switch value {
		case "mm":
			want = "mp"
		case "mp", "identicon", "monsterid", "wavatar", "retro", "robohash", "blank", "404":
		default:
			u := urlOracle(value)
			if u == nil || u.Path == "" || len(value) > 2048 {
				if got != "" || !errors.Is(err, ErrInvalidFallback) || !errors.Is(err, ErrInvalidOption) {
					t.Fatalf("invalid fallback %q returned %q, %v", value, got, err)
				}
				return
			}
		}
		if got != want || err != nil {
			t.Fatalf("validateFallback(%q) = %q, %v; want %q", value, got, err, want)
		}
		// The encoded value stays one query parameter, and it round-trips:
		// parsing the query of a built URL gives back the fallback exactly.
		g, _ := New(Fallback(got))
		raw, err := g.URL("a@b.c")
		if err != nil {
			t.Fatalf("URL with fallback %q: %v", got, err)
		}
		built, _ := url.Parse(raw)
		q := built.Query()
		if len(q["d"]) != 1 || q["d"][0] != got || len(q) != 3 {
			t.Fatalf("the d parameter of %q is %v, want exactly %q", raw, q, got)
		}
	})
}

// FuzzBaseURL checks that a base URL is always an absolute http or https URL
// without user information, a query, or a fragment, and that a hash appended
// to it lands in its path.
func FuzzBaseURL(f *testing.F) {
	for _, seed := range []string{
		"", "https://mirror.example.com/avatar", "https://mirror.example.com/avatar/",
		"http://127.0.0.1:8080/", "ftp://example.com/avatar/", "https://user:pass@example.com/avatar/",
		"https://example.com/avatar/?a=1", "https://example.com/avatar/#frag", "https:opaque/path",
		"https://example.com:70000/avatar/", "https://example.com:/avatar/", "https://example.com/a b/",
		"https://example.com/a%2Fb/", "HTTPS://EXAMPLE.COM/AVATAR/", "https://[::1]/avatar/",
		"https://example.com/?", "https://example.com/a.jpg#", "//example.com/a/", "https:///a/",
		"https://example.com/ünïcödé/", "https://example.com/" + strings.Repeat("a", 3000),
		"https://example.com/a%2F", "https://example.com/avatar%2F", "https://example.com/%2F/",
		"https://example.com/#", "https://[127.0.0.1]/", "https://0x7f.1/", "https://0177.0.0.1/", "https://127.1/",
	} {
		f.Add(seed)
	}
	// Bases the rule must accept, so a validator that refused everything would fail.
	for _, raw := range []string{
		"https://mirror.example.com/avatar", "https://mirror.example.com/avatar/",
		"http://127.0.0.1:8080/", "https://example.com", "https://example.com/",
		"https://example.com/a/b", "https://[::1]/avatar/", "https://[::1]:8080/x",
		"https://www.gravatar.com/avatar/", "https://secure.gravatar.com/avatar/",
	} {
		if _, err := validateBaseURL(raw); err != nil {
			f.Fatalf("the rule must accept %q: %v", raw, err)
		}
	}
	f.Fuzz(func(t *testing.T, raw string) {
		base, err := validateBaseURL(raw)
		u := urlOracle(raw)
		if u == nil || u.ForceQuery || u.RawQuery != "" ||
			strings.ContainsAny(raw, "%#") || dottedIPv4(u.Hostname()) {
			if base != "" || !errors.Is(err, ErrInvalidBaseURL) || !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("invalid base %q returned %q, %v", raw, base, err)
			}
			return
		}
		path := u.Path
		if !strings.HasSuffix(path, "/") {
			path += "/"
		}
		want := u.Scheme + "://" + u.Host + (&url.URL{Path: path}).EscapedPath()
		if base != want || err != nil {
			t.Fatalf("validateBaseURL(%q) = %q, %v; want %q", raw, base, err, want)
		}
		const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		if full := buildURL(config{baseURL: base}, digest); full != want+digest {
			t.Fatalf("URL on base %q = %q; want %q", raw, full, want+digest)
		}
	})
}

// urlOracle checks the absolute hierarchical URL shared by the two options.
func urlOracle(raw string) *url.URL {
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r >= 127 || r == '\\' }) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.Opaque != "" || !hostPortOracle(u.Host) {
		return nil
	}
	return u
}

func dottedIPv4(host string) bool {
	name, dotted := strings.CutSuffix(host, ".")
	return dotted && net.ParseIP(name).To4() != nil
}

// FuzzValidGroupName checks that a group name is either accepted whole or
// refused with ErrInvalidGroupName, and that an accepted name is a plain
// identifier no template can use to smuggle a path, a query or a space.
func FuzzValidGroupName(f *testing.F) {
	for _, seed := range []string{
		"", "default", "small", "small-secure", "thumb-2x", "profile_thumbnail", "DEFAULT",
		"small secure", "profile.thumbnail", "small/secure", " a", "a\x1b[31m", "<script>", "x?y=1",
		"a#b", "ünïcödé", "small\u200b", strings.Repeat("a", 64), strings.Repeat("a", 65),
		"a\x00", "a\nb",
	} {
		f.Add(seed)
	}
	// Names the rule must accept, so a validator that refused everything would fail.
	for _, name := range []string{"small", "small-secure", "thumb-2x", "profile_thumbnail", "DEFAULT", "A1", "0", "_"} {
		if err := ValidGroupName(name); err != nil {
			f.Fatalf("the rule must accept %q: %v", name, err)
		}
	}
	f.Fuzz(func(t *testing.T, name string) {
		err := ValidGroupName(name)
		// The rule stated independently: a plain identifier, not "default".
		want := name != "" && name != "default" && len(name) <= 64
		for i := range len(name) {
			if c := name[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				want = false
			}
		}
		if (err == nil) != want {
			t.Fatalf("ValidGroupName(%q) = %v, want accepted=%v", name, err, want)
		}
		if err == nil {
			return
		}
		if !errors.Is(err, ErrInvalidGroupName) || !errors.Is(err, ErrInvalidOption) {
			t.Fatalf("ValidGroupName(%q) = %v, want ErrInvalidGroupName", name, err)
		}
		// The error is one fixed sentence for every bad name, so a crafted
		// name cannot put anything into a log through it. It is compared to
		// the expected text itself, not to the input: an input equal to the
		// sentence must not be mistaken for a leak.
		const badNameText = "gravatar: invalid group name: use ASCII letters, digits, hyphens and underscores"
		const reservedNameText = "gravatar: invalid group name: the default group's name cannot be reused, and a name cannot be empty"
		const longNameText = "gravatar: invalid group name: a group name is at most 64 characters"
		wantText := badNameText
		if name == "" || name == "default" {
			wantText = reservedNameText
		} else if len(name) > 64 {
			wantText = longNameText
		}
		if err.Error() != wantText {
			t.Fatalf("ValidGroupName(%q) = %q, want %q", name, err.Error(), wantText)
		}
	})
}

// Hosts the rule must accept and must refuse, so that a validator that
// refused everything or accepted anything would fail.
var (
	mustAcceptHosts = []string{
		"example.com", "www.gravatar.com", "example.com.", "a.b.c", "api2.example.com", "s3.amazonaws.com",
		"xn--e28h", "xn--bcher-kva.example", "192.168.0.1", "127.0.0.1", "[::1]", "[2001:db8::1]", "[::1]:8080",
		"c0a8", "abc", "d", "c", "1example", "example1", "x7f", "ff", "7f",
		// Names that only look numeric: no parser reads them as an address.
		"deadbeef", "7f000001", "c0a80001", "x7f000001", "abc123", "example.0xg", "0y7",
	}
	mustRefuseHosts = []string{
		"0x7f000001", "0X7F000001", "0x7f.0.0.1", "0xC0A80001", "0x7f.1",
		// "0x" with no digits after it is 0.0.0.0 to a browser.
		"0x", "0X", "0x.", "example.0x", "www.0X",
		"999.999.999.999", "256.1.1.1", "01.2.3.4", "1.2.3.4.5", "example.com:0", "example.com:65536",
		"example.com:abc", "example.com:", "-example.com", "example-.com", "exa_mple.com", ".example.com",
		"example..com", "example.com..", "", "exa mple.com", "example.com\n", "[::1%eth0]",
		// A bracketed IPv4 such as [127.0.0.1] is refused earlier, by url.Parse,
		// before this rule sees the host; TestOptionErrorSentinels covers it.
		// A number is an address, not a name.
		"0", "1", "12", "123", "1234", "0xa",
	}
)

// FuzzHostPort checks the host and port rule both ways: against the lists
// above, so that a validator which refused everything, or accepted anything,
// would fail, and against a statement of the rule written out here.
func FuzzHostPort(f *testing.F) {
	for _, h := range mustAcceptHosts {
		if err := hostPortOK(h); err != nil {
			f.Fatalf("the rule must accept %q: %v", h, err)
		}
		f.Add(h)
	}
	for _, h := range mustRefuseHosts {
		if err := hostPortOK(h); err == nil {
			f.Fatalf("the rule must refuse %q", h)
		}
		f.Add(h)
	}
	f.Fuzz(func(t *testing.T, hostport string) {
		err := hostPortOK(hostport)
		if want := hostPortOracle(hostport); (err == nil) != want {
			t.Fatalf("hostPortOK(%q) = %v; want accepted = %v", hostport, err, want)
		}
	})
}

func hostPortOracle(hostport string) bool {
	// The rule, stated independently.
	//
	// Split off the port first: everything after the closing bracket of a
	// bracketed literal, or after the last colon when there is no bracket.
	host, port := hostport, ""
	if strings.HasPrefix(hostport, "[") {
		if i := strings.IndexByte(hostport, ']'); i >= 0 {
			host, port = hostport[:i+1], hostport[i+1:]
			// After a closing bracket only a port may follow, written as
			// ":<digits>". Anything else refuses the whole host.
			if rest := port; rest != "" && (rest[0] != ':' || len(rest) == 1) {
				host = "!trailing text after bracket"
			}
			port = strings.TrimPrefix(port, ":")
		}
	} else if i := strings.LastIndexByte(hostport, ':'); i >= 0 {
		host, port = hostport[:i], hostport[i+1:]
	}
	// A port is absent, or 1 to 65535 in decimal. Leading zeros are allowed.
	// A colon without a port is refused.
	portOK := port == "" && !strings.HasSuffix(hostport, ":")
	if port != "" {
		n, err := strconv.Atoi(port)
		portOK = err == nil && isAll(port, isDecDigit) && n >= 1 && n <= 65535
	}
	// A colon in a host is only allowed inside brackets; url.Parse refuses
	// an authority like "0::A" before this rule ever sees it.
	hostOK := host != "" && (strings.HasPrefix(host, "[") || !strings.Contains(host, ":"))
	switch {
	case !hostOK:
		// already refused above
	case strings.HasPrefix(host, "["):
		// A bracketed literal holds an IPv6 address and no zone.
		inner := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		hostOK = strings.HasSuffix(host, "]") && !strings.Contains(inner, "%") &&
			net.ParseIP(inner) != nil && strings.Contains(inner, ":")
	case net.ParseIP(strings.TrimSuffix(host, ".")) != nil && strings.Count(strings.TrimSuffix(host, "."), ".") == 3 &&
		isAll(strings.ReplaceAll(strings.TrimSuffix(host, "."), ".", ""), isDecDigit):
		// A dotted-decimal IPv4 address, each part below 256.
		for _, part := range strings.Split(strings.TrimSuffix(host, "."), ".") {
			if part == "" || len(part) > 1 && part[0] == '0' || len(part) == 3 && part > "255" || len(part) > 3 {
				hostOK = false
			}
		}
	default:
		// Otherwise a DNS name: labels of ASCII letters, digits and
		// hyphens, none empty, none starting or ending with a hyphen,
		// at most 63 bytes each, and the last label not a number.
		name := strings.TrimSuffix(host, ".")
		// Anything that is not an ASCII letter, a digit, a hyphen or a dot
		// refuses the name, control characters included.
		hostOK = name != "" && len(name) <= 253 && isAll(strings.ReplaceAll(name, ".", ""), func(c byte) bool {
			return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
		})
		for _, label := range strings.Split(name, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				hostOK = false
			}
		}
		if hostOK && whatwgEndsInNumber(name) {
			hostOK = false
		}
	}
	return portOK && hostOK
}

// whatwgEndsInNumber is the URL standard's "ends in a number" checker,
// written here from the specification and sharing no code with the
// validator. It is what makes a browser turn a host into an IPv4 address.
//
//	Let parts be the result of strictly splitting input on ".".
//	If the last item in parts is the empty string, remove the last item.
//	Let last be the last item in parts.
//	If last is not the empty string and contains only ASCII digits, return true.
//	If parsing last as an IPv4 number does not return failure, return true.
//	Return false.
//
// An IPv4 number without a "0x" prefix is digits in radix 8 or 10, so the
// second step adds one case to the first: "0x" or "0X" and then zero or more
// hexadecimal digits. The specification notes the same equivalence.
func whatwgEndsInNumber(host string) bool {
	parts := strings.Split(host, ".")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	if len(parts) == 0 {
		return false
	}
	last := parts[len(parts)-1]
	if onlyDecimal(last) {
		return true
	}
	for _, prefix := range []string{"0x", "0X"} {
		if rest, ok := strings.CutPrefix(last, prefix); ok && onlyHexDigits(rest) {
			return true
		}
	}
	return false
}

func onlyDecimal(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func onlyHexDigits(s string) bool {
	return strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

func isDecDigit(c byte) bool { return c >= '0' && c <= '9' }

// isAll is this file's own, so the oracle shares no helper with the validator.
func isAll(s string, ok func(byte) bool) bool {
	for i := range len(s) {
		if !ok(s[i]) {
			return false
		}
	}
	return s != ""
}

// hostPortOK applies the package's rule to a host, or a host and port.
func hostPortOK(hostport string) error {
	return validateHostPort(&url.URL{Scheme: "https", Host: hostport}, ErrInvalidBaseURL)
}

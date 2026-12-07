package gravatar

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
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
		valid := validEmail(email)
		// URL and the rule agree, whichever the verdict.
		_, err := Gravatar{}.URL(email)
		if got := err == nil; got != valid {
			t.Fatalf("validEmail(%q) = %v but URL err = %v", email, valid, err)
		}
		if !valid {
			return
		}

		// Independent description of an accepted address, written from the
		// rule and not with its helpers.
		if len(email) > 254 || !utf8.ValidString(email) {
			t.Fatalf("accepted an address that is over 254 bytes or not UTF-8: %q", email)
		}
		for _, r := range email {
			if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
				t.Fatalf("accepted an address with control character %q", r)
			}
		}
		// The separator is the first '@' outside a quoted string, since a
		// quoted local part may contain '@'.
		at := -1
		for i, inQuote := 0, false; i < len(email) && at < 0; i++ {
			switch email[i] {
			case '\\':
				if inQuote {
					i++
				}
			case '"':
				inQuote = !inQuote
			case '@':
				if !inQuote {
					at = i
				}
			}
		}
		if at <= 0 || at == len(email)-1 || strings.Contains(email[at+1:], "@") {
			t.Fatalf("accepted an address whose '@' is not where the domain starts: %q", email)
		}
		local, domain := email[:at], email[at+1:]
		if domain == "" || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") ||
			strings.Contains(domain, "..") {
			t.Fatalf("accepted a malformed domain: %q", domain)
		}
		for _, label := range strings.Split(domain, ".") {
			if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				t.Fatalf("accepted a malformed domain label: %q", label)
			}
		}
		// The local part is atoms separated by single dots, and a quoted string
		// starts an atom and ends it. Everything inside quotes is allowed, so
		// the structure is read with the quotes removed.
		var atoms string
		inQuote, escaped := false, false
		for i := 0; i < len(local); i++ {
			c := local[i]
			switch {
			case escaped:
				escaped = false
			case inQuote && c == '\\':
				escaped = true
			case c == '"':
				inQuote = !inQuote
				atoms += "Q" // one quoted string is one whole atom
			case !inQuote:
				atoms += string(c)
			}
		}
		if inQuote || escaped {
			t.Fatalf("accepted a local part with an unclosed quote or escape: %q", local)
		}
		if atoms == "" || strings.HasPrefix(atoms, ".") || strings.HasSuffix(atoms, ".") || strings.Contains(atoms, "..") {
			t.Fatalf("accepted a malformed local part: %q", local)
		}

		// The URL is built from known parts: the default host, the path
		// avatar/<hash>.jpg, and the query s=80&d=mp&r=g. Nothing of the
		// address is in it. The parts are compared whole, so a local part that
		// happens to be "gravatar" is not mistaken for a leak into the host.
		want := sha256Hex(normalizeEmail(email))
		raw := Gravatar{}.mustURL(t, email)
		const prefix = "https://www.gravatar.com/avatar/"
		if !strings.HasPrefix(raw, prefix) {
			t.Fatalf("the URL is not on the default host: %q", raw)
		}
		rest := raw[len(prefix):]
		if rest != want+".jpg?s=80&d=mp&r=g" {
			t.Fatalf("the URL after the host is %q, want <hash>.jpg?s=80&d=mp&r=g", rest)
		}
	})
}

// mustURL builds the URL for an address the rule accepted, and fails the
// test if it cannot be built.
func (Gravatar) mustURL(t *testing.T, email string) string {
	t.Helper()
	raw, err := Gravatar{}.URL(email)
	if err != nil {
		t.Fatalf("URL rejected an address the rule accepted: %q, %v", email, err)
	}
	return raw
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
		if err != nil {
			if !errors.Is(err, ErrInvalidFallback) || !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("validateFallback(%q) = %v, want ErrInvalidFallback", value, err)
			}
			return
		}
		switch got {
		case FallbackMysteryPerson, FallbackIdenticon, FallbackMonsterID, FallbackWavatar,
			FallbackRetro, FallbackRobohash, FallbackBlank, FallbackNotFound:
			return // a named default image
		}
		// Otherwise it is a URL, and it has to be one that is safe to send.
		u, perr := url.Parse(got)
		if perr != nil || u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("accepted %q as a URL fallback", value)
		}
		if u.User != nil || u.Host == "" || u.Path == "" || u.Opaque != "" {
			t.Fatalf("accepted a fallback URL without a host and a path, or with user information: %q", value)
		}
		for i := range len(got) {
			if got[i] > 0x7e || got[i] <= ' ' || got[i] == '\\' {
				t.Fatalf("accepted a fallback URL with byte %q: %q", got[i], value)
			}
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
		if err != nil {
			if !errors.Is(err, ErrInvalidBaseURL) || !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("validateBaseURL(%q) = %v, want ErrInvalidBaseURL", raw, err)
			}
			return
		}
		u, perr := url.Parse(base)
		if perr != nil || u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("accepted %q as a base URL", raw)
		}
		if u.User != nil || u.Host == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
			t.Fatalf("accepted a base URL with user information, a query or a fragment: %q", raw)
		}
		// The digest is appended to the path as a path segment of its own, on
		// the wire: the escaped path ends with "/" and the digest, so no
		// percent-escape can have glued them into one segment.
		const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		full := buildURL(config{baseURL: base}, digest)
		fu, ferr := url.Parse(full)
		if ferr != nil || fu.Host != u.Host || fu.Scheme != u.Scheme {
			t.Fatalf("a URL built on base %q changes host or scheme: %q", raw, full)
		}
		if !strings.HasSuffix(fu.EscapedPath(), "/"+digest) {
			t.Fatalf("the digest is not a path segment of its own under base %q: %q", raw, fu.EscapedPath())
		}
		// The base is a plain prefix as written: the input held no escape and
		// no fragment. Characters such as "!" are escaped on the way out by
		// the URL library, as for any URL, so it is the input that is
		// checked, not the output.
		if strings.Contains(raw, "%") || strings.Contains(raw, "#") {
			t.Fatalf("base URL %q holds an escape or a fragment and was accepted", raw)
		}
	})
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
		// A port is absent, or 1 to 65535 written in at most five decimals.
		// A colon with nothing after it is not an absent port: it is a refusal.
		// A port is absent, or 1 to 65535 written in decimal digits only: a
		// sign, a space or any other character refuses it.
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
		if portOK && hostOK && err != nil {
			t.Fatalf("refused %q, which the rule accepts: %v", hostport, err)
		}
		if (!portOK || !hostOK) && err == nil {
			t.Fatalf("accepted %q, which the rule refuses", hostport)
		}
	})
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

package gravatar

import (
	"errors"
	"net/url"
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

		// The URL puts the hash of the normalised address on the wire, as one
		// path segment, and nothing of the address.
		raw, err := Gravatar{}.URL(email)
		if err != nil {
			t.Fatalf("URL rejected an address the rule accepted: %q, %v", email, err)
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("URL built a URL that does not parse: %q, %v", raw, err)
		}
		want := hashNormalized(normalizeEmail(email), SHA256)
		segments := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(segments) != 2 || segments[0] != "avatar" ||
			segments[1] != want+".jpg" && segments[1] != want {
			t.Fatalf("the URL path is not avatar/<hash>.jpg: %q for %q", u.Path, email)
		}
		// The address itself is not in the URL. This can only be checked for a
		// local part long enough that it cannot occur in a hex hash by chance:
		// a short one, such as "000", is in almost every hash.
		if len(local) >= 8 && !isHex(strings.ToLower(local)) {
			for _, part := range []string{u.Path, u.RawQuery, u.Fragment, u.Host} {
				if strings.Contains(part, local) {
					t.Fatalf("the URL carries the local part: %q in %q", local, part)
				}
			}
		}
	})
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
		// The error is the same whatever the name: a fixed sentence, with
		// nothing from the input in it. Checking that the message "does not
		// contain the name" would be wrong here, since a short name made of
		// common letters occurs in any English sentence.
		if len(name) > 12 && strings.Contains(err.Error(), name) {
			t.Fatalf("the error repeats the group name %q: %q", name, err.Error())
		}
	})
}

// isHex reports whether s is made of hexadecimal digits only.
func isHex(s string) bool {
	for i := range len(s) {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return s != ""
}

// splitAddress returns the local part and the domain of an address that
// validEmail accepted.
func splitAddress(email string) (local, domain string, ok bool) {
	at, ok := localPartEnd(email)
	if !ok {
		return "", "", false
	}
	return email[:at], email[at+1:], true
}

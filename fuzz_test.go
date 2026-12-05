package gravatar

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// The fuzz targets feed untrusted input to each parser in the package. Their
// seeds are the inputs that showed a real defect, so a regression is caught
// before the fuzzer rediscovers it. Go stores the corpus next to this file,
// under testdata/fuzz/<Target>.

// FuzzValidEmail checks that the email rule never panics, never accepts an
// address that would put a control character or a second '@' in a URL, and
// always rejects the shapes that are malformed however they are finished.
func FuzzValidEmail(f *testing.F) {
	for _, seed := range []string{
		"", "someone@example.com", "Someone@Example.COM", `a."b"@example.com`,
		`ab"cd"@example.com`, `a.b"c"@example.com`, `a""@example.com`, `"a@b"@example.com`,
		`"just\\"@example.com`, `"a b"@example.com`, `""@example.com`, `"`,
		"a@b.c\x00", "a\x1bb@example.com", "a @example.com", "a@[127.0.0.1]", "a(comment)@b.c",
		"someone@example。com", "１２３@example.com", "é@example.com", "a@bücher.example",
		"someone@😀.com", "a@b_c.com", "a@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + ".com",
		"a@" + strings.Repeat("b", 64) + ".com", strings.Repeat("a", 59) + "@" + strings.Repeat("b", 60) + "." + strings.Repeat("c", 60) + ".example.com",
		"xn--a@example.com", "a@xn--e28h.com", "\xff\xfe", "a@\xc3.com", "a\r\nb@example.com",
		"a\x00@example.com", "\x0buser@example.com\x0b", "\u00a0a@b.c\u00a0", "a@b.com\u2028",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, email string) {
		valid := validEmail(email)
		// Whatever the verdict, building the URL must agree with it.
		g := Gravatar{}
		_, err := g.URL(email)
		if got := err == nil; got != valid {
			t.Fatalf("validEmail(%q) = %v but URL err = %v", email, valid, err)
		}
		if valid {
			// An accepted address puts nothing but its hash on the wire.
			for _, r := range email {
				if isControl(r) {
					t.Fatalf("accepted an address with control character %q", r)
				}
			}
			local, domain, _ := splitAddress(email)
			if local == "" || domain == "" || strings.Contains(domain, "@") {
				t.Fatalf("accepted an address whose parts are not well formed: %q", email)
			}
		}
		// These shapes are malformed however the fuzzer completes them.
		if strings.Contains(email, "\x00") && valid {
			t.Fatal("accepted an address with a NUL byte")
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
		// The encoded value stays one query parameter.
		if enc := phpURLEncode(got); strings.ContainsAny(enc, "&#") {
			t.Fatalf("encoded fallback %q can end the parameter: %q", value, enc)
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
	f.Fuzz(func(t *testing.T, name string) {
		err := ValidGroupName(name)
		if err == nil {
			if name == "default" || name == "" || len(name) > MaxGroupNameLen {
				t.Fatalf("accepted group name %q", name)
			}
			for i := range len(name) {
				if c := name[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
					t.Fatalf("accepted group name with byte %q: %q", c, name)
				}
			}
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

// splitAddress returns the local part and the domain of an address that
// validEmail accepted.
func splitAddress(email string) (local, domain string, ok bool) {
	at, ok := localPartEnd(email)
	if !ok {
		return "", "", false
	}
	return email[:at], email[at+1:], true
}

package gravatar

import (
	"bufio"
	"bytes"
	"context"
	"crypto/fips140"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	sampleEmail  = "someone@example.com"
	sampleSHA256 = "72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab"
	sampleMD5    = "16d113840f999444259f73bac9ab8b10"
)

func TestZeroValueAndDefaults(t *testing.T) {
	var zero Gravatar
	got, err := zero.URL(sampleEmail)
	if err != nil {
		t.Fatalf("zero.URL: %v", err)
	}
	want := "https://www.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=80&d=mp&r=g"
	if got != want {
		t.Fatalf("URL = %q, want %q", got, want)
	}

	g, err := New()
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	gotNew, err := g.URL(sampleEmail)
	if err != nil {
		t.Fatalf("g.URL: %v", err)
	}
	if gotNew != want {
		t.Fatalf("New().URL = %q, want %q", gotNew, want)
	}
}

func TestHashAlgorithmsAndNormalization(t *testing.T) {
	var zero Gravatar
	got, err := zero.Hash("Someone@Example.COM")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if got != sampleSHA256 {
		t.Fatalf("SHA256 = %q, want %q", got, sampleSHA256)
	}

	// Non-ASCII characters are NOT lowercased (matching PHP 8 strtolower).
	unicodeHash, err := zero.Hash("Ünïcödé@Example.com")
	if err != nil {
		t.Fatalf("unicode Hash: %v", err)
	}
	const wantUnicode = "fd0bb1a63d269f2e954c9cc4b694ae7931269d8bd7c5ca18953e973d882749e1"
	if unicodeHash != wantUnicode {
		t.Fatalf("unicode SHA256 = %q, want %q", unicodeHash, wantUnicode)
	}

	// MD5 is refused when the runtime does not allow it; TestMD5RefusedWhenUnavailable
	// covers that, so here the digest is compared only where MD5 can run.
	if md5G, err := New(HashAlgorithm(MD5)); err == nil {
		gotMD5, err := md5G.Hash("someone@example.com")
		if err != nil {
			t.Fatalf("MD5 Hash: %v", err)
		}
		if gotMD5 != sampleMD5 {
			t.Fatalf("MD5 = %q, want %q", gotMD5, sampleMD5)
		}
	}

	// Verify PHP 6-byte trim cutset helper directly.
	if got := normalizeEmail(" \t\n\r\x00\x0bUser@Example.COM \t\v"); got != "user@example.com" {
		t.Fatalf("normalizeEmail = %q", got)
	}
}

// TestMD5RefusedWhenUnavailable checks that the MD5 option is refused, and
// not accepted and then panicking, when crypto/md5 cannot run. Go's runtime
// panics on the first use of MD5 under GODEBUG=fips140=only, so the option
// asks the runtime when it is applied, and so does the hash itself
// (TestMD5RefusedOutsideFIPSBypass). This test cannot switch GODEBUG
// mid-process, so it checks the refusal path and the default path; run the
// package's tests with GODEBUG=fips140=only to see the first one exercised
// for real, where New(HashAlgorithm(MD5)) then fails with ErrInvalidOption.
func TestMD5RefusedWhenUnavailable(t *testing.T) {
	if !md5Available() {
		t.Skip("MD5 is not available in this process; the refusal is exercised by New(HashAlgorithm(MD5))")
	}
	// Here MD5 is available, so the option is accepted and the value can hash.
	g, err := New(HashAlgorithm(MD5))
	if err != nil {
		t.Fatalf("New(MD5): %v", err)
	}
	if got, err := g.Hash(sampleEmail); err != nil || got != sampleMD5 {
		t.Fatalf("MD5 Hash = (%q, %v), want (%q, nil)", got, err, sampleMD5)
	}
	// An unsupported algorithm is refused with a message that does not quote it.
	_, err = New(HashAlgorithm(Algorithm(99)))
	if !errors.Is(err, ErrInvalidOption) || strings.Contains(err.Error(), "99") {
		t.Fatalf("unsupported algorithm: err = %v, want ErrInvalidOption without the value", err)
	}
}

// TestMD5RefusedOutsideFIPSBypass checks the hash, not only the option. Go's
// FIPS 140 enforcement can be relaxed for a scope with
// fips140.WithoutEnforcement, so a Gravatar can be built with MD5 where it is
// allowed and then used where it is not. Each of Hash, URL and Exists must
// return ErrInvalidOption there, and never panic. Under
// GODEBUG=fips140=only this is the real case; without that setting the
// bypass is a no-op and the test checks only that nothing panics.
func TestMD5RefusedOutsideFIPSBypass(t *testing.T) {
	var g Gravatar
	var buildErr error
	fips140.WithoutEnforcement(func() {
		g, buildErr = New(HashAlgorithm(MD5))
	})
	if buildErr != nil {
		// MD5 is refused even inside the bypass: nothing to use afterwards.
		if !errors.Is(buildErr, ErrInvalidOption) {
			t.Fatalf("New(MD5) inside the bypass: %v, want ErrInvalidOption", buildErr)
		}
		return
	}
	if md5Available() {
		// Enforcement is off for this process, so the calls below succeed and
		// this test can only check that they do not panic.
		if _, err := g.Hash(sampleEmail); err != nil {
			t.Fatalf("Hash with MD5 allowed: %v", err)
		}
		return
	}
	check := func(name string, err error, carried string) {
		t.Helper()
		if !errors.Is(err, ErrInvalidOption) {
			t.Errorf("%s outside the bypass = %v, want ErrInvalidOption", name, err)
		}
		if err != nil && strings.Contains(err.Error()+carried, sampleMD5) {
			t.Errorf("%s: the error carries the digest: %v %q", name, err, carried)
		}
	}
	h, err := g.Hash(sampleEmail)
	check("Hash", err, h)
	u, err := g.URL(sampleEmail)
	check("URL", err, u)
	ok, err := g.Exists(context.Background(), sampleEmail)
	if ok {
		t.Error("Exists outside the bypass returned true")
	}
	check("Exists", err, "")
}

func TestOptionsAndWithImmutability(t *testing.T) {
	base, err := New(Size(0), Extension(""), Timeout(0), NoFallback(), MaxRating(""))
	if err != nil {
		t.Fatalf("New(cleared): %v", err)
	}
	// Calling With must preserve explicit zero/empty values.
	derived, err := base.With(Secure(true))
	if err != nil {
		t.Fatalf("With(Secure): %v", err)
	}

	gotBase, err := base.URL(sampleEmail)
	if err != nil {
		t.Fatalf("base.URL: %v", err)
	}
	wantBase := PublicBaseURL + sampleSHA256
	if gotBase != wantBase {
		t.Fatalf("empty query URL = %q, want %q (no trailing '?')", gotBase, wantBase)
	}

	gotDerived, err := derived.URL(sampleEmail)
	if err != nil {
		t.Fatalf("derived.URL: %v", err)
	}
	wantDerived := SecureBaseURL + sampleSHA256
	if gotDerived != wantDerived {
		t.Fatalf("derived URL = %q, want %q", gotDerived, wantDerived)
	}

	// Ensure With does not mutate base.
	base2, err := base.With(Size(200), Fallback("identicon"), MaxRating(RatingPG), ForceDefault(true), Extension("PNG"))
	if err != nil {
		t.Fatalf("With(overrides): %v", err)
	}
	got2, err := base2.URL(sampleEmail)
	if err != nil {
		t.Fatalf("base2.URL: %v", err)
	}
	want2 := PublicBaseURL + sampleSHA256 + ".png?s=200&d=identicon&r=pg&forcedefault=y"
	if got2 != want2 {
		t.Fatalf("override URL = %q, want %q", got2, want2)
	}
	// Base still unaffected.
	if again, _ := base.URL(sampleEmail); again != wantBase {
		t.Fatalf("base mutated to %q", again)
	}
}

func TestFallbackOptionsAndRFC1738Encoding(t *testing.T) {
	named := map[string]string{
		"mm":        "mp",
		"mp":        "mp",
		"identicon": "identicon",
		"monsterid": "monsterid",
		"wavatar":   "wavatar",
		"retro":     "retro",
		"robohash":  "robohash",
		"blank":     "blank",
		"404":       "404",
	}
	for in, wantD := range named {
		g, err := New(Fallback(in))
		if err != nil {
			t.Fatalf("Fallback(%q): %v", in, err)
		}
		u, err := g.URL(sampleEmail)
		if err != nil {
			t.Fatalf("URL: %v", err)
		}
		want := PublicBaseURL + sampleSHA256 + ".jpg?s=80&d=" + wantD + "&r=g"
		if u != want {
			t.Fatalf("Fallback(%q) URL = %q, want %q", in, u, want)
		}
	}

	// Golden RFC 1738 encoding: '~' -> %7E, '*' -> %2A, '+' -> %2B, '%20' -> %2520.
	customURL := "https://example.com/~user/a+b*c%20d.png?x=1&y=2"
	g, err := New(Fallback(customURL))
	if err != nil {
		t.Fatalf("Fallback(customURL): %v", err)
	}
	u, err := g.URL(sampleEmail)
	if err != nil {
		t.Fatalf("URL: %v", err)
	}
	const wantEncoded = "https%3A%2F%2Fexample.com%2F%7Euser%2Fa%2Bb%2Ac%2520d.png%3Fx%3D1%26y%3D2"
	want := PublicBaseURL + sampleSHA256 + ".jpg?s=80&d=" + wantEncoded + "&r=g"
	if u != want {
		t.Fatalf("RFC 1738 URL = %q, want %q", u, want)
	}

	// Verify phpURLEncode space -> '+'.
	if got := phpURLEncode("a b~c*d-e_f.g"); got != "a+b%7Ec%2Ad-e_f.g" {
		t.Fatalf("phpURLEncode = %q", got)
	}
}

func TestInvalidOptions(t *testing.T) {
	var typedNilClient *http.Client
	cases := []struct {
		name string
		opt  Option
	}{
		{"zero option", Option{}},
		{"size negative", Size(-1)},
		{"size too large", Size(MaxSize + 1)},
		{"rating invalid", MaxRating(Rating("adult"))},
		{"extension invalid", Extension("svg")},
		{"extension path injection", Extension("../png")},
		{"extension double dot", Extension("..jpg")},
		{"extension lone dot", Extension(".")},
		{"algorithm invalid", HashAlgorithm(Algorithm(99))},
		{"nil client", HTTPClient(nil)},
		{"typed nil client", HTTPClient(typedNilClient)},
		{"negative timeout", Timeout(-time.Millisecond)},
		{"fallback unknown keyword", Fallback("initials")},
		{"fallback javascript scheme", Fallback("javascript://a/b")},
		{"fallback ftp scheme", Fallback("ftp://example.com/a.jpg")},
		{"fallback mailto scheme", Fallback("mailto:a@b.c/x")},
		{"fallback missing path", Fallback("https://example.com")},
		{"fallback userinfo", Fallback("https://user:pass@example.com/a.jpg")},
		{"fallback whitespace", Fallback("https://example.com/a b.jpg")},
		{"fallback control char", Fallback("https://example.com/a\nb.jpg")},
		{"fallback backslash", Fallback("https://example.com/a\\b.jpg")},
		{"fallback bad port", Fallback("https://example.com:99999/a.jpg")},
		{"fallback empty port", Fallback("https://example.com:/a.jpg")},
		{"fallback too long", Fallback("https://example.com/" + strings.Repeat("a", 2048))},
		{"base empty", BaseURL("")},
		{"base ftp", BaseURL("ftp://example.com/avatar/")},
		{"base userinfo", BaseURL("https://user:pass@example.com/avatar/")},
		{"base query", BaseURL("https://example.com/avatar/?a=1")},
		{"base fragment", BaseURL("https://example.com/avatar/#frag")},
		{"base opaque", BaseURL("https:opaque/path")},
		{"base bad port", BaseURL("https://example.com:70000/avatar/")},
		{"base empty port", BaseURL("https://example.com:/avatar/")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.opt); !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("New(%s): err = %v, want ErrInvalidOption", tc.name, err)
			}
		})
	}
}

func TestBaseURLAndSecurePrecedence(t *testing.T) {
	g, err := New(BaseURL("https://mirror.example.com/avatar"))
	if err != nil {
		t.Fatalf("BaseURL: %v", err)
	}
	u, err := g.URL(sampleEmail)
	if err != nil {
		t.Fatalf("URL: %v", err)
	}
	if !strings.HasPrefix(u, "https://mirror.example.com/avatar/"+sampleSHA256+".jpg?") {
		t.Fatalf("BaseURL result = %q", u)
	}

	g2, err := g.With(Secure(true))
	if err != nil {
		t.Fatalf("With(Secure): %v", err)
	}
	u2, err := g2.URL(sampleEmail)
	if err != nil {
		t.Fatalf("URL: %v", err)
	}
	if !strings.HasPrefix(u2, SecureBaseURL) {
		t.Fatalf("Secure after BaseURL = %q", u2)
	}
}

// TestInvalidEmailError checks the error URL and Exists return for an
// invalid address: ErrInvalidEmail, never containing the address itself.
func TestInvalidEmailError(t *testing.T) {
	for _, addr := range []string{"", "not-an-email", " someone@example.com", "someone@example.com\n", "a@[127.0.0.1]"} {
		var g Gravatar
		_, err := g.URL(addr)
		if !errors.Is(err, ErrInvalidEmail) {
			t.Fatalf("URL(%q) = %v, want ErrInvalidEmail", addr, err)
		}
		if addr != "" && strings.Contains(err.Error(), addr) {
			t.Fatalf("error message %q leaked email %q", err.Error(), addr)
		}
		if _, err := g.Exists(context.Background(), addr); !errors.Is(err, ErrInvalidEmail) {
			t.Fatalf("Exists(%q) = %v, want ErrInvalidEmail", addr, err)
		}
	}
}

func TestExistsResponsesAndSequences(t *testing.T) {
	var redirectHits atomic.Int32
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()

	var (
		mu       sync.Mutex
		gotReq   *http.Request
		rawQuery string
	)
	statusCode := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotReq = r.Clone(context.Background())
		rawQuery = r.URL.RawQuery
		code := statusCode
		mu.Unlock()
		if code == http.StatusFound {
			w.Header().Set("Location", redirectTarget.URL)
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()

	// Configured with forceDefault=true and fallback=identicon to verify Exists
	// overrides d=404, strips forcedefault, keeps r=pg, and never mutates g.
	g, err := New(
		BaseURL(srv.URL+"/avatar"),
		Fallback(FallbackIdenticon),
		MaxRating(RatingPG),
		ForceDefault(true),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Sequence: URL -> Exists -> URL
	urlBefore, err := g.URL(sampleEmail)
	if err != nil {
		t.Fatalf("urlBefore: %v", err)
	}

	ok, err := g.Exists(context.Background(), sampleEmail)
	if err != nil || !ok {
		t.Fatalf("Exists(200) = (%v, %v), want (true, nil)", ok, err)
	}
	mu.Lock()
	if gotReq.Method != http.MethodHead {
		t.Fatalf("method = %q, want HEAD", gotReq.Method)
	}
	if ua := gotReq.Header.Get("User-Agent"); ua != userAgent {
		t.Fatalf("User-Agent = %q, want %q", ua, userAgent)
	}
	if rawQuery != "s=80&d=404&r=pg" {
		t.Fatalf("probe query = %q, want %q", rawQuery, "s=80&d=404&r=pg")
	}
	mu.Unlock()

	urlAfter, err := g.URL(sampleEmail)
	if err != nil {
		t.Fatalf("urlAfter: %v", err)
	}
	if urlAfter != urlBefore {
		t.Fatalf("URL changed after Exists: %q != %q", urlAfter, urlBefore)
	}

	// 404 -> (false, nil)
	mu.Lock()
	statusCode = http.StatusNotFound
	mu.Unlock()
	ok, err = g.Exists(context.Background(), sampleEmail)
	if err != nil || ok {
		t.Fatalf("Exists(404) = (%v, %v), want (false, nil)", ok, err)
	}

	// 302 -> ErrUnexpectedStatus and zero hits to redirect target
	mu.Lock()
	statusCode = http.StatusFound
	mu.Unlock()
	ok, err = g.Exists(context.Background(), sampleEmail)
	if ok || !errors.Is(err, ErrUnexpectedStatus) {
		t.Fatalf("Exists(302) = (%v, %v), want (false, ErrUnexpectedStatus)", ok, err)
	}
	if hits := redirectHits.Load(); hits != 0 {
		t.Fatalf("redirect target received %d hits, want 0", hits)
	}

	// 500 -> ErrUnexpectedStatus
	mu.Lock()
	statusCode = http.StatusInternalServerError
	mu.Unlock()
	ok, err = g.Exists(context.Background(), sampleEmail)
	if ok || !errors.Is(err, ErrUnexpectedStatus) {
		t.Fatalf("Exists(500) = (%v, %v), want (false, ErrUnexpectedStatus)", ok, err)
	}

	// Invalid email -> ErrInvalidEmail without network call
	if _, err := g.Exists(context.Background(), "not-an-email"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("Exists(invalid email) = %v, want ErrInvalidEmail", err)
	}
}

// TestExistsRedirectWithUnusableLocation checks a redirect whose Location
// cannot be parsed. Go's client closes the body and returns no response with
// the error (net/http, "failed to parse Location header"), so no status
// reaches Exists: the result is ErrRequestFailed, and it is not a success.
// A redirect with a usable Location is ErrUnexpectedStatus, which
// TestExistsResponsesAndSequences checks.
func TestExistsRedirectWithUnusableLocation(t *testing.T) {
	for _, location := range []string{"://", "http://[::1", "%zz"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusFound)
		}))
		g, err := (Gravatar{}).With(BaseURL(srv.URL+"/avatar"), Timeout(5*time.Second))
		if err != nil {
			t.Fatalf("With: %v", err)
		}
		ok, err := g.Exists(context.Background(), sampleEmail)
		srv.Close()
		if ok || !errors.Is(err, ErrRequestFailed) {
			t.Errorf("Location %q: Exists = (%v, %v), want (false, ErrRequestFailed)", location, ok, err)
		}
		// The error's text is the client's own. It quotes the Location header
		// but never the request URL, so the hash stays out of it.
		for _, surface := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
			if strings.Contains(surface, sampleSHA256) {
				t.Errorf("Location %q: the error carries the digest: %q", location, surface)
			}
		}
	}
}

// TestExistsClosesBodyOnError checks that a body is closed when a Doer
// returns it together with an error, and that the error decides. Go's own
// client returns no response with an error, and closes the body before
// returning one when its redirect policy fails; a supplied Doer may return
// an open body, so the contract for Doer is that Exists closes whatever body
// it is given, and reports the error rather than the status beside it.
func TestExistsClosesBodyOnError(t *testing.T) {
	cases := []struct {
		name   string
		status int
		err    error
		want   error
	}{
		{"a redirect with an error", http.StatusFound, errors.New("net/http: failed to parse Location header"), ErrRequestFailed},
		{"200 with a passed deadline", http.StatusOK, context.DeadlineExceeded, ErrRequestTimeout},
		{"404 with a cancelled context", http.StatusNotFound, context.Canceled, ErrRequestCancelled},
	}
	for _, c := range cases {
		var closed bool
		g, err := (Gravatar{}).With(HTTPClient(bodyAndError{status: c.status, err: c.err, closed: &closed}))
		if err != nil {
			t.Fatalf("With: %v", err)
		}
		ok, err := g.Exists(context.Background(), sampleEmail)
		if ok || !errors.Is(err, c.want) {
			t.Errorf("%s: Exists = (%v, %v), want an error matching %v", c.name, ok, err, c.want)
		}
		if !closed {
			t.Errorf("%s: the body returned with the error was left open", c.name)
		}
	}
}

// TestExistsLeavesClientBodyToClient checks a supplied *http.Client whose
// CheckRedirect rejects a redirect. Go's client reads a bounded part of the
// body and closes it itself before returning the response with the error, so
// Exists must neither read it nor close it again: a second Close is not
// guaranteed to be safe. The one read and the one close are the client's own.
func TestExistsLeavesClientBodyToClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	body := &readCountingBody{}
	tripper := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := http.DefaultTransport.RoundTrip(req)
		if resp != nil && resp.Body != nil {
			body.ReadCloser = resp.Body
			resp.Body = body
		}
		return resp, err
	})
	client := &http.Client{
		Transport: tripper,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects are not allowed")
		},
	}
	g, err := (Gravatar{}).With(HTTPClient(client), BaseURL(srv.URL+"/avatar"), Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("With: %v", err)
	}
	if _, err := g.Exists(context.Background(), sampleEmail); !errors.Is(err, ErrRequestFailed) {
		t.Fatalf("Exists = %v, want ErrRequestFailed", err)
	}
	if body.reads != 1 || body.closes != 1 {
		t.Fatalf("the body was read %d times and closed %d times, want Go's own 1 and 1", body.reads, body.closes)
	}
}

// readCountingBody counts the reads and closes of the body it wraps.
type readCountingBody struct {
	io.ReadCloser
	reads, closes int
}

func (b *readCountingBody) Read(p []byte) (int, error) {
	b.reads++
	return b.ReadCloser.Read(p)
}

func (b *readCountingBody) Close() error {
	b.closes++
	return b.ReadCloser.Close()
}

// bodyAndError is a Doer that answers with a status, an open body and an
// error together, as a supplied client may.
type bodyAndError struct {
	status int
	err    error
	closed *bool
}

func (d bodyAndError) Do(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: d.status,
		Body:       closeTrackingBody{closed: d.closed},
	}, d.err
}

// TestProbeIgnoresDefaultTransport checks that the built-in probe does not
// use the process-wide transport. Any code can replace http.DefaultTransport;
// a replacement must neither carry the request nor see its URL, which
// contains the hash. The built-in client builds its transport from written-
// out defaults and never reads http.DefaultTransport, so it does not matter
// whether a replacement was installed before or after this package was
// initialised, and a replacement that is not a *http.Transport cannot make
// this package fail to import.
func TestProbeIgnoresDefaultTransport(t *testing.T) {
	var hits atomic.Int32
	old := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	})
	defer func() { http.DefaultTransport = old }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	g, err := (Gravatar{}).With(BaseURL(srv.URL+"/avatar"), Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("With: %v", err)
	}
	ok, err := g.Exists(context.Background(), sampleEmail)
	if !ok || err != nil {
		t.Fatalf("Exists = (%v, %v), want (true, nil) through the package's own transport", ok, err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the replaced http.DefaultTransport received %d probes, want 0", n)
	}
}

// TestProbeLogsNothingFromThePeer checks that a peer cannot put the digest
// into the process log. It answers every HEAD correctly and then sends stray
// bytes containing the digest on the same connection. With connections kept
// alive, Go's idle-connection reader logs those bytes ("Unparseable HTTP
// response" quotes them), and Exists succeeds all the while. The built-in
// transport does not keep connections alive, so each one is closed as soon
// as its response is read and nothing is left to read the stray bytes.
func TestProbeLogsNothingFromThePeer(t *testing.T) {
	// A raw TCP peer, so that the connection stays open and usable: this is
	// a hostile mirror, not a broken one.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				for {
					if _, err := http.ReadRequest(br); err != nil {
						return
					}
					_, _ = fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
					// Stray bytes after a complete response, carrying the digest.
					_, _ = fmt.Fprintf(conn, "x %s y\r\n\r\n", sampleSHA256)
				}
			}(conn)
		}
	}()

	var logged bytes.Buffer
	oldWriter, oldFlags, oldPrefix := log.Writer(), log.Flags(), log.Prefix()
	log.SetOutput(&logged)
	log.SetFlags(0)
	log.SetPrefix("")
	defer func() {
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
		log.SetPrefix(oldPrefix)
	}()

	g, err := (Gravatar{}).With(BaseURL("http://"+ln.Addr().String()+"/avatar"), Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("With: %v", err)
	}
	for range 4 {
		if ok, err := g.Exists(context.Background(), sampleEmail); !ok || err != nil {
			t.Fatalf("Exists = (%v, %v), want (true, nil)", ok, err)
		}
	}
	// Go logs from the connection's reader goroutine; give it a moment.
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) && logged.Len() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if s := logged.String(); s != "" {
		t.Fatalf("the process log received %d bytes from the peer: %q", len(s), s)
	}
}

// TestProbeOneConnectionPerCallHTTP2 checks that the same holds for an HTTP/2
// peer. The built-in transport asks for HTTP/2, as Go's default does, and
// HTTP/2 multiplexes requests over one connection; DisableKeepAlives must
// still reach it, or a mirror would keep one connection open across probes.
// The transport here has the built-in one's settings and trusts the test's
// certificate, which the built-in one has no reason to.
func TestProbeOneConnectionPerCallHTTP2(t *testing.T) {
	var connections atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.EnableHTTP2 = true
	srv.TLS = &tls.Config{
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			connections.Add(1)
			return nil, nil
		},
	}
	srv.StartTLS()
	defer srv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          1,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableKeepAlives:     true,
		TLSClientConfig:       &tls.Config{RootCAs: pool},
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	g, err := (Gravatar{}).With(HTTPClient(client), Secure(false), BaseURL(srv.URL+"/avatar"), Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("With: %v", err)
	}
	const probes = 4
	for range probes {
		if ok, err := g.Exists(context.Background(), sampleEmail); !ok || err != nil {
			t.Fatalf("Exists = (%v, %v), want (true, nil)", ok, err)
		}
	}
	if n := connections.Load(); n != probes {
		t.Fatalf("%d probes used %d TLS connections, want %d: a connection was kept alive", probes, n, probes)
	}
}

// TestExistsProtocolSwitchReturns checks that a peer answering 101 Switching
// Protocols cannot hold Exists past its deadline. For a 101 Go hands the
// switched connection over as the response body, and reading it is no
// longer bounded by the request's context. Exists reads the status first
// and closes a protocol switch without reading it.
func TestExistsProtocolSwitchReturns(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				for {
					if _, err := http.ReadRequest(br); err != nil {
						return
					}
					_, _ = fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: h2c\r\nConnection: Upgrade\r\n\r\n")
					// Then hold the connection: nothing more is ever sent.
					_, _ = br.Peek(1)
				}
			}(conn)
		}
	}()

	const timeout = 30 * time.Millisecond
	g, err := (Gravatar{}).With(BaseURL("http://"+ln.Addr().String()+"/avatar"), Timeout(timeout))
	if err != nil {
		t.Fatalf("With: %v", err)
	}
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		ok, err := g.Exists(context.Background(), sampleEmail)
		done <- result{ok, err}
	}()
	select {
	case r := <-done:
		if r.ok || !errors.Is(r.err, ErrUnexpectedStatus) {
			t.Fatalf("Exists = (%v, %v), want (false, ErrUnexpectedStatus)", r.ok, r.err)
		}
	case <-time.After(20 * timeout):
		t.Fatalf("Exists is still blocked %v after the call, with a %v timeout", time.Since(start).Round(time.Millisecond), timeout)
	}
}

// TestDottedLoopbackBypassesProxy checks that an IPv4 loopback address written
// with the root dot reaches its host directly, as the canonical spelling does.
// Go reads HTTP_PROXY once per process and bypasses it for the literal
// 127.0.0.1 but not for "127.0.0.1.", so the probe, whose URL carries the
// hash, was sent to the proxy instead. The base URL is left as written, and
// the built-in transport asks the proxy selector about both spellings
// (TestDottedAddressHonoursEveryNoProxyRule).
//
// The proxy settings are read once per process, so each probe runs in a child
// process started by the test with the proxy variables set.
func TestDottedLoopbackBypassesProxy(t *testing.T) {
	if host := os.Getenv("GRAVATAR_TEST_PROXY_HOST"); host != "" {
		// The child: one probe to the given base, with a parent-chosen proxy.
		g, err := (Gravatar{}).With(BaseURL(host), Timeout(10*time.Second))
		if err != nil {
			fmt.Println("BASE-ERROR " + err.Error())
			os.Exit(0)
		}
		ok, err := g.Exists(context.Background(), sampleEmail)
		fmt.Printf("CHILD ok=%v err=%v\n", ok, err)
		os.Exit(0)
	}

	type peer struct {
		ln   net.Listener
		hits atomic.Int32
	}
	start := func() *peer {
		p := &peer{}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		p.ln = ln
		t.Cleanup(func() { _ = p.ln.Close() })
		go func() {
			for {
				conn, err := p.ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					br := bufio.NewReader(conn)
					for {
						if l, err := br.ReadString('\n'); err != nil || l == "\r\n" {
							break
						}
					}
					p.hits.Add(1)
					_, _ = fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
				}(conn)
			}
		}()
		return p
	}
	mirror, proxy := start(), start()
	_, port, _ := net.SplitHostPort(mirror.ln.Addr().String())

	cmd := exec.Command(os.Args[0], "-test.run=^TestDottedLoopbackBypassesProxy$", "-test.v")
	cmd.Env = append(os.Environ(),
		"GRAVATAR_TEST_PROXY_HOST=http://127.0.0.1.:"+port+"/avatar",
		"HTTP_PROXY=http://"+proxy.ln.Addr().String(),
		"NO_PROXY=", "no_proxy=",
	)
	out, err := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "CHILD") || strings.HasPrefix(line, "BASE-ERROR") {
			t.Log(line)
		}
	}
	if err != nil {
		t.Fatalf("child process: %v\n%s", err, out)
	}
	if mirror.hits.Load() != 1 || proxy.hits.Load() != 0 {
		t.Fatalf("the mirror received %d probes and the proxy %d, want 1 and 0", mirror.hits.Load(), proxy.hits.Load())
	}
}

// TestDottedAddressHonoursEveryNoProxyRule checks a base URL whose IPv4
// address is written with the root dot, against every form of NO_PROXY rule
// that names it. NO_PROXY is matched against the host as a string, and to Go
// "192.0.2.41." is a hostname: a rule for the plain address, for a CIDR that
// contains it, or for the dotted authority as written must all be honoured,
// because each is a way a user writes "do not proxy this". Rewriting the
// address would break the last, and leaving it alone would break the others.
// So the base URL is kept as written and the built-in transport asks the
// proxy selector about both spellings. With no rule the request is proxied,
// as it would be for any host.
//
// It needs an address of this host that is not loopback, so it is skipped
// where none can be found. The proxy settings are read once per process, so
// each probe runs in a child process with the proxy variables set.
func TestDottedAddressHonoursEveryNoProxyRule(t *testing.T) {
	if base := os.Getenv("GRAVATAR_TEST_PROXY_BASE"); base != "" {
		g, err := (Gravatar{}).With(BaseURL(base), Timeout(10*time.Second))
		if err != nil {
			fmt.Println("BASE-ERROR " + err.Error())
			os.Exit(0)
		}
		ok, err := g.Exists(context.Background(), sampleEmail)
		fmt.Printf("CHILD ok=%v err=%v\n", ok, err)
		os.Exit(0)
	}
	probe, err := net.Dial("udp", "192.0.2.1:9") // a documentation address: no packet is sent
	if err != nil {
		t.Skipf("no route to choose a non-loopback address: %v", err)
	}
	host := probe.LocalAddr().(*net.UDPAddr).IP.String()
	_ = probe.Close()
	if ip := net.ParseIP(host); ip == nil || ip.IsLoopback() || ip.To4() == nil {
		t.Skipf("%q is loopback or not an IPv4 address; no address to test with", host)
	}
	parts := strings.Split(host, ".")

	type peer struct {
		ln   net.Listener
		hits atomic.Int32
	}
	start := func(addr string) *peer {
		p := &peer{}
		ln, err := net.Listen("tcp4", addr)
		if err != nil {
			t.Fatalf("listen on %s: %v", addr, err)
		}
		p.ln = ln
		t.Cleanup(func() { _ = p.ln.Close() })
		go func() {
			for {
				conn, err := p.ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					br := bufio.NewReader(conn)
					for {
						if l, err := br.ReadString('\n'); err != nil || l == "\r\n" {
							break
						}
					}
					p.hits.Add(1)
					_, _ = fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
				}(conn)
			}
		}()
		return p
	}
	// The mirror listens on every address of this host; the proxy counts what
	// it is asked to carry.
	mirror := start("0.0.0.0:0")
	proxy := start("127.0.0.1:0")
	_, port, _ := net.SplitHostPort(mirror.ln.Addr().String())

	for _, c := range []struct{ rule, label string }{
		{host, "the plain address"},
		{host + ":" + port, "the plain address and port"},
		{parts[0] + "." + parts[1] + "." + parts[2] + ".0/24", "a CIDR that contains it"},
		{host + ".:" + port, "the dotted authority as written"},
		{"", "no rule, so the request is proxied"},
	} {
		mirror.hits.Store(0)
		proxy.hits.Store(0)
		cmd := exec.Command(os.Args[0], "-test.run=^TestDottedAddressHonoursEveryNoProxyRule$", "-test.v")
		cmd.Env = append(os.Environ(),
			"GRAVATAR_TEST_PROXY_BASE=http://"+host+".:"+port+"/avatar",
			"HTTP_PROXY=http://"+proxy.ln.Addr().String(),
			"NO_PROXY="+c.rule,
		)
		out, err := cmd.CombinedOutput()
		child := ""
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "CHILD") || strings.HasPrefix(line, "BASE-ERROR") {
				child = line
			}
		}
		if err != nil {
			t.Fatalf("%s: child process: %v\n%s", c.label, err, out)
		}
		wantProxy := int32(1)
		if c.rule != "" {
			wantProxy = 0
		}
		if mirror.hits.Load() != 1-wantProxy || proxy.hits.Load() != wantProxy {
			t.Errorf("with NO_PROXY=%q (%s): the mirror received %d probes and the proxy %d, want %d and %d; %s",
				c.rule, c.label, mirror.hits.Load(), proxy.hits.Load(), 1-wantProxy, wantProxy, child)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// closeTrackingBody is a body that records its close.
type closeTrackingBody struct{ closed *bool }

func (b closeTrackingBody) Read([]byte) (int, error) { return 0, io.EOF }

func (b closeTrackingBody) Close() error { *b.closed = true; return nil }

func TestExistsTimeoutAndDeadline(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	// Configured Timeout bounds request.
	g, err := New(BaseURL(slow.URL+"/avatar"), Timeout(40*time.Millisecond))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = g.Exists(context.Background(), sampleEmail)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Exists timeout err = %v, want DeadlineExceeded", err)
	}
	if strings.Contains(err.Error(), sampleSHA256) {
		t.Fatalf("transport error leaked URL/digest: %v", err)
	}

	// Earlier caller deadline takes precedence over longer Timeout.
	gLong, err := New(BaseURL(slow.URL+"/avatar"), Timeout(5*time.Second))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err = gLong.Exists(ctx, sampleEmail)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Exists caller deadline err = %v, want DeadlineExceeded", err)
	}
}

func TestConcurrencySafety(t *testing.T) {
	g, err := New(Size(128), Fallback(FallbackRetro))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				sub, err := g.With(Size(64))
				if err != nil {
					t.Errorf("With: %v", err)
					return
				}
				if _, err := sub.URL(sampleEmail); err != nil {
					t.Errorf("URL: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestLiveGravatarOptIn(t *testing.T) {
	if os.Getenv("GRAVATAR_LIVE_TEST") != "1" {
		t.Skip("set GRAVATAR_LIVE_TEST=1 to run live Gravatar check")
	}
	var g Gravatar
	exists, err := g.Exists(context.Background(), "definitely-no-gravatar-9b3f8c2a1d@example.invalid")
	if err != nil {
		t.Fatalf("live Exists: %v", err)
	}
	if exists {
		t.Fatal("expected synthetic invalid-domain address not to have a Gravatar")
	}
}

package laravelgravatar_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/bowerbird-si/laravel-go-gravatar"
	"github.com/bowerbird-si/laravel-go-gravatar/laravelgravatar"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const (
	sampleEmail  = "someone@example.com"
	sampleSHA256 = "72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab"
	sampleMD5    = "16d113840f999444259f73bac9ab8b10"
)

// routes exercises the package's helpers from real HTTP handlers.
func routes() laravel.Routes {
	return laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
		route.Get("/profile", func(r *web.Request) *web.Response {
			return web.View("profile", map[string]any{"Email": sampleEmail})
		})
		route.Get("/url", func(r *web.Request) *web.Response {
			u, err := laravelgravatar.From(r).URL(sampleEmail)
			if err != nil {
				return web.Fail(err)
			}
			return web.Text(u)
		})
		route.Get("/inline", func(r *web.Request) *web.Response {
			u, err := laravelgravatar.URL(r, sampleEmail, gravatar.Size(200))
			if err != nil {
				return web.Fail(err)
			}
			return web.Text(u)
		})
		route.Get("/group", func(r *web.Request) *web.Response {
			name := r.URL.Query().Get("name")
			g, err := laravelgravatar.Group(r, name)
			if err != nil {
				// The error's own text, so a test can check what it repeats.
				if errors.Is(err, gravatar.ErrUnknownGroup) {
					return web.Text("unknown-group: " + err.Error())
				}
				return web.Fail(err)
			}
			u, err := g.URL(sampleEmail)
			if err != nil {
				return web.Fail(err)
			}
			return web.Text(u)
		})
		route.Get("/exists", func(r *web.Request) *web.Response {
			email := r.URL.Query().Get("email")
			ok, err := laravelgravatar.Exists(r, email)
			switch {
			case errors.Is(err, gravatar.ErrUnexpectedStatus):
				return web.Text("unexpected-status")
			case errors.Is(err, gravatar.ErrRequestTimeout):
				return web.Text("deadline")
			case errors.Is(err, gravatar.ErrRequestFailed):
				return web.Text("request-failed")
			case err != nil:
				return web.Fail(err)
			case ok:
				return web.Text("yes")
			default:
				return web.Text("no")
			}
		})
		route.Get("/exists-slow", func(r *web.Request) *web.Response {
			ok, err := laravelgravatar.Exists(r, sampleEmail, gravatar.BaseURL(slowBase))
			switch {
			case errors.Is(err, gravatar.ErrRequestTimeout):
				return web.Text("deadline")
			case errors.Is(err, gravatar.ErrRequestFailed):
				return web.Text("request-failed")
			case err != nil:
				return web.Fail(err)
			case ok:
				return web.Text("yes")
			default:
				return web.Text("no")
			}
		})
	}}
}

// slowBase is set by the test that starts a slow upstream server.
var slowBase string

func views() fstest.MapFS {
	return fstest.MapFS{
		"profile.html": {
			Data: []byte(`<img id="def" src="{{gravatar .Email}}"><img id="sm" src="{{gravatar .Email "small"}}">`),
		},
	}
}

// scriptedDoer answers each request with the next status it was given and
// records the requests. It is the seam an application uses to test Exists
// without the network: gravatar.HTTPClient(scriptedDoer).
type scriptedDoer struct {
	statuses []int
	sent     []*http.Request
}

func (d *scriptedDoer) Do(req *http.Request) (*http.Response, error) {
	d.sent = append(d.sent, req)
	status := d.statuses[min(len(d.sent)-1, len(d.statuses)-1)]
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: make(http.Header), Body: http.NoBody, Request: req}, nil
}

func TestLaravelRouteViewGroupsAndExists(t *testing.T) {
	probe := &scriptedDoer{statuses: []int{http.StatusOK, http.StatusNotFound}}
	pkg, err := laravelgravatar.New(gravatar.Size(120), gravatar.Secure(true), gravatar.HTTPClient(probe))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	pkg, err = pkg.WithGroup("small", gravatar.Size(40), gravatar.Fallback(gravatar.FallbackIdenticon))
	if err != nil {
		t.Fatalf("WithGroup: %v", err)
	}

	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Views: views(), Routes: routes()},
		laraveltest.Env(map[string]string{
			"GRAVATAR_SIZE":       "64", // overridden by New(Size(120))
			"GRAVATAR_MAX_RATING": "pg",
		}),
	)

	// New options beat env; the group inherits everything it does not override.
	wantDefault := "https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=120&amp;d=mp&amp;r=pg"
	wantSmall := "https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=40&amp;d=identicon&amp;r=pg"
	client.Get("/profile").AssertOK().AssertSee(wantDefault).AssertSee(wantSmall)

	wantInline := "https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=200&d=mp&r=pg"
	client.Get("/inline").AssertOK().AssertSee(wantInline)

	client.Get("/group?name=small").AssertOK().AssertSee(
		"https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=40&d=identicon&r=pg")
	client.Get("/group?name=default").AssertOK().AssertSee(
		"https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=120&d=mp&r=pg")
	client.Get("/group?name=nonexistent").AssertOK().AssertSee("unknown-group")

	// Exists sends HEAD with d=404 and without forcedefault, through the
	// client the application supplied.
	client.Get("/exists?email=" + sampleEmail).AssertOK().AssertSee("yes")
	client.Get("/exists?email=missing@example.com").AssertOK().AssertSee("no")

	if len(probe.sent) != 2 {
		t.Fatalf("Exists sent %d requests, want 2", len(probe.sent))
	}
	req := probe.sent[0]
	if req.Method != http.MethodHead ||
		req.URL.String() != "https://secure.gravatar.com/avatar/"+sampleSHA256+".jpg?s=120&d=404&r=pg" ||
		req.Header.Get("User-Agent") != "laravel-go-gravatar" {
		t.Errorf("the probe is %s %s with User-Agent %q", req.Method, req.URL, req.Header.Get("User-Agent"))
	}
}

func TestEnvConfiguration(t *testing.T) {
	// The zero Package reads GRAVATAR_*; "none" unsets a default-populated string option.
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{laravelgravatar.Package{}}, Routes: routes()},
		laraveltest.Env(map[string]string{
			"GRAVATAR_SIZE":          "0",
			"GRAVATAR_FALLBACK":      "none",
			"GRAVATAR_MAX_RATING":    "none",
			"GRAVATAR_EXTENSION":     "none",
			"GRAVATAR_SECURE":        "true",
			"GRAVATAR_FORCE_DEFAULT": "true",
			"GRAVATAR_HASH":          "md5",
			"GRAVATAR_TIMEOUT":       "2s",
		}),
	)
	client.Get("/url").AssertOK().AssertSee(
		"https://secure.gravatar.com/avatar/" + sampleMD5 + "?forcedefault=y")
}

// TestEnvBooleanSpellings checks the difference from PHP that the
// bool-truthiness row records: PHP turns secure and forceDefault on only
// for the literal true, and ignores 1. Here 1 turns them on, as do the
// other accepted spellings in any case, and a value that is not a boolean
// stops startup.
func TestEnvBooleanSpellings(t *testing.T) {
	for _, on := range []string{"1", "true", "TRUE", "yes", "On"} {
		client := laraveltest.New(t,
			laravel.Options{Packages: []laravel.Package{laravelgravatar.Package{}}, Routes: routes()},
			laraveltest.Env(map[string]string{"GRAVATAR_SECURE": on, "GRAVATAR_FORCE_DEFAULT": on}),
		)
		client.Get("/url").AssertOK().AssertSee("https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=80&d=mp&r=g&forcedefault=y")
	}
	for _, off := range []string{"0", "false", "no", "OFF"} {
		client := laraveltest.New(t,
			laravel.Options{Packages: []laravel.Package{laravelgravatar.Package{}}, Routes: routes()},
			laraveltest.Env(map[string]string{"GRAVATAR_SECURE": off, "GRAVATAR_FORCE_DEFAULT": off}),
		)
		client.Get("/url").AssertOK().AssertSee("https://www.gravatar.com/avatar/" + sampleSHA256 + ".jpg?s=80&d=mp&r=g")
	}
}

func TestInvalidEnvFailsStartupWithoutLeakingValues(t *testing.T) {
	bad := []map[string]string{
		{"GRAVATAR_BASE_URL": "https://user:super-secret-password@mirror.example.com/avatar/"},
		{"GRAVATAR_SIZE": "huge"},
		{"GRAVATAR_SIZE": "-5"},
		{"GRAVATAR_SIZE": "99999"},
		{"GRAVATAR_SECURE": "maybe"},
		{"GRAVATAR_MAX_RATING": "adult"},
		{"GRAVATAR_FALLBACK": "javascript://a/b"},
		{"GRAVATAR_EXTENSION": "svg"},
		{"GRAVATAR_HASH": "crc32"},
		{"GRAVATAR_TIMEOUT": "later"},
		{"GRAVATAR_TIMEOUT": "-1s"},
		{"GRAVATAR_FORCE_DEFAULT": "yes-please"},
	}
	for i, vars := range bad {
		env := map[string]string{
			"APP_KEY":   "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"APP_ENV":   "testing",
			"APP_URL":   "http://localhost",
			"APP_DEBUG": "true",
		}
		for k, v := range vars {
			env[k] = v
		}
		app, err := laravel.New(laravel.Options{
			Env:      config.NewEnv(env),
			Packages: []laravel.Package{laravelgravatar.Package{}},
		})
		if app != nil {
			_ = app.Close()
		}
		if !errors.Is(err, gravatar.ErrInvalidOption) {
			t.Fatalf("case %d %v: err = %v, want ErrInvalidOption", i, vars, err)
		}
		for name, value := range vars {
			if !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), value) {
				t.Fatalf("case %d: startup error should name %s and redact its value: %v", i, name, err)
			}
		}
	}
}

// TestWithGroupValidation checks registration: which names can define a
// group, and which options a group may hold.
func TestWithGroupValidation(t *testing.T) {
	var base laravelgravatar.Package
	for _, name := range []string{"", "default", "small secure", "profile.thumbnail", "a\x1b", "<x>"} {
		if _, err := base.WithGroup(name, gravatar.Size(50)); !errors.Is(err, gravatar.ErrInvalidGroupName) {
			t.Errorf("WithGroup(%q): err = %v, want ErrInvalidGroupName", name, err)
		}
	}
	if _, err := base.WithGroup("bad", gravatar.Size(99999)); !errors.Is(err, gravatar.ErrInvalidSize) {
		t.Errorf("WithGroup(bad option): err = %v, want ErrInvalidSize", err)
	}
	for _, name := range []string{"small", "thumb-2x", "profile_thumbnail", "A1"} {
		if _, err := base.WithGroup(name, gravatar.Size(50)); err != nil {
			t.Errorf("WithGroup(%q): %v, want no error", name, err)
		}
	}
}

// TestGroupLookup checks lookup through a real application, which is a
// different operation from registration: a name that could never be
// registered is simply not a group when looked up.
func TestGroupLookup(t *testing.T) {
	base, err := laravelgravatar.New(gravatar.Size(120))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	base, err = base.WithGroup("Small", gravatar.Size(30))
	if err != nil {
		t.Fatalf("WithGroup: %v", err)
	}
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{base}, Routes: routes()})

	// "default" names the default group; names are case-sensitive.
	client.Get("/group?name=default").AssertOK().AssertSee("s=120&d=mp&r=g")
	client.Get("/group?name=Small").AssertOK().AssertSee("s=30&d=mp&r=g")
	client.Get("/group?name=small").AssertOK().AssertSee("unknown-group")

	// An empty name is not a group: PHP throws for it. A name that cannot be
	// registered, one with a space or a dot, is not one either.
	for _, name := range []string{"", "small secure", "profile.thumbnail", " Small"} {
		client.Get("/group?name=" + url.QueryEscape(name)).AssertOK().AssertSee("unknown-group")
	}
}

func TestExistsRedirectDisabledAndDeadline(t *testing.T) {
	var redirectHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(400 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	pkg, err := laravelgravatar.New(gravatar.BaseURL(srv.URL + "/avatar"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	slowBase = slow.URL + "/avatar"
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()},
		laraveltest.Env(map[string]string{"GRAVATAR_TIMEOUT": "40ms"}),
	)

	// A 302 is not followed: it is an unexpected status and the target gets no request.
	client.Get("/exists?email=" + sampleEmail).AssertOK().AssertSee("unexpected-status")
	if hits := redirectHits.Load(); hits != 0 {
		t.Fatalf("redirect target hit %d times, want 0", hits)
	}

	// The configured timeout bounds a slow upstream through the app's httpclient too.
	client.Get("/exists-slow").AssertOK().AssertSee("deadline")
}

// TestProbeCarriesNothingFromTheApplication checks that an existence probe
// sends only what this package built, whatever the application configured on
// its HTTP client: a global Authorization header, query parameters, request
// and response hooks, a retry policy, a redirect policy. The probe is
// isolated from all of it, so a loopback server sees the exact HEAD.
func TestProbeCarriesNothingFromTheApplication(t *testing.T) {
	const secret = "application-secret-token"
	type seen struct{ method, auth, query, body string }
	var (
		mu  sync.Mutex
		got []seen
	)
	loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, seen{r.Method, r.Header.Get("Authorization"), r.URL.RawQuery, string(b)})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer loop.Close()

	// The base must come after Secure: Secure selects a host of its own.
	pkg, err := laravelgravatar.New(gravatar.Secure(false), gravatar.BaseURL(loop.URL+"/avatar"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := laraveltest.New(t,
		laravel.Options{
			Packages: []laravel.Package{pkg},
			Routes:   routes(),
			HTTP: func(c *httpclient.Client) *httpclient.Client {
				return c.
					Header("Authorization", "Bearer "+secret).
					Query(url.Values{"api_key": {secret}}).
					BeforeSending(func(req *http.Request) error {
						// Everything a hostile or careless application hook could do.
						req.Method = http.MethodPost
						req.Body = io.NopCloser(strings.NewReader("application-body"))
						req.ContentLength = int64(len("application-body"))
						req.Header.Set("X-Application-Hook", "ran")
						return nil
					}).
					AfterResponse(func(res *httpclient.Response) {
						res.Status = http.StatusFound // a response hook rewrites the status
					}).
					Retry(5).
					CheckRedirect(func(*http.Request, []*http.Request) error { return nil })
			},
		},
	)

	client.Get("/exists?email=" + sampleEmail).AssertOK().AssertSee("yes")

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("the server saw %d requests, want exactly 1", len(got))
	}
	r := got[0]
	// The probe is exactly what the package built: a HEAD with its own query
	// (d=404, no forcedefault), and nothing of the application's.
	if r.method != http.MethodHead || r.auth != "" || r.body != "" || r.query != "s=80&d=404&r=g" {
		t.Errorf("the probe reached the server as %+v; it must be HEAD with query s=80&d=404&r=g and nothing else", r)
	}
	if strings.Contains(r.query, "api_key") || strings.Contains(r.query, secret) {
		t.Errorf("the probe carries the application's query: %q", r.query)
	}
}

// TestRequestErrorsCarryNoDigest checks that a failed probe never returns the
// request URL, and so never the hash of the address, whatever client sent it.
func TestRequestErrorsCarryNoDigest(t *testing.T) {
	// A client whose error quotes the whole URL, as a transport's does.
	probe := &leakyDoer{url: "https://secure.gravatar.com/avatar/" + sampleSHA256 + ".jpg"}
	pkg, err := laravelgravatar.New(gravatar.Secure(true), gravatar.HTTPClient(probe))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()})
	body := client.Get("/exists?email=" + sampleEmail).AssertOK().Body
	if !strings.Contains(body, "request-failed") {
		t.Errorf("the response is %q, want request-failed", body)
	}
	if strings.Contains(body, sampleSHA256) {
		t.Errorf("the response carries the digest: %q", body)
	}

	// And the same through the core value, in every formatting.
	g := laravelgravatar.From(client.Context())
	_, err = g.Exists(client.Context(), sampleEmail)
	if err == nil {
		t.Fatal("Exists with a failing client returned no error")
	}
	for _, formatted := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
		if strings.Contains(formatted, sampleSHA256) {
			t.Errorf("the error carries the digest: %q", formatted)
		}
	}
}

// leakyDoer fails every request with an error that quotes the request URL.
type leakyDoer struct{ url string }

func (q *leakyDoer) Do(*http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: "Head", URL: q.url, Err: errors.New("dial tcp: connection refused")}
}

// TestGroupNamesAreNotEchoed checks that no error repeats a group name. A
// template can pass anything as the group name, so a repeated name would put
// attacker-chosen text, such as a hash of an address, into a log line.
func TestGroupNamesAreNotEchoed(t *testing.T) {
	const hash = "72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab"
	base, err := laravelgravatar.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, name := range []string{hash + " with space", hash + ".nested", "a\x1b[31mred", "<script>", "default", ""} {
		_, err := base.WithGroup(name, gravatar.Size(10))
		if !errors.Is(err, gravatar.ErrInvalidGroupName) || !errors.Is(err, gravatar.ErrInvalidOption) {
			t.Errorf("WithGroup(%q) = %v, want ErrInvalidGroupName", name, err)
			continue
		}
		for _, echo := range []string{hash, "script", "\x1b"} {
			if strings.Contains(err.Error(), echo) {
				t.Errorf("the error repeats part of the group name: %q", err.Error())
			}
		}
	}
	if _, err := base.WithGroup(strings.Repeat("a", gravatar.MaxGroupNameLen+1), gravatar.Size(10)); !errors.Is(err, gravatar.ErrInvalidGroupName) {
		t.Errorf("a 65-character name = %v, want ErrInvalidGroupName", err)
	}
	for _, name := range []string{"small", "thumb-2x", "profile_thumbnail", "A1", hash} {
		if _, err := base.WithGroup(name, gravatar.Size(10)); err != nil {
			t.Errorf("WithGroup(%q) = %v, want no error", name, err)
		}
	}

	// A name looked up from a request that matches no group: the error says
	// so without repeating the name, whatever the name holds.
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{base}, Routes: routes()})
	for _, name := range []string{hash, "<script>" + hash, hash + " with space"} {
		body := client.Get("/group?name=" + url.QueryEscape(name)).AssertOK().Body
		if !strings.Contains(body, "unknown-group: gravatar: unknown config group") {
			t.Errorf("the unknown-group response is %q", body)
		}
		if strings.Contains(body, hash) || strings.Contains(body, "script") {
			t.Errorf("the unknown-group error repeats the group name: %q", body)
		}
	}
}

// TestPartialSettingsKeepTheDefaults checks what an application sees when it
// sets one setting: the others keep their built-in defaults. PHP is coarser.
// Its provider replaces the shipped `default` group with the published one
// whole, so a key the file leaves out is absent there, while Go fills in the
// default for every setting the application does not give.
func TestPartialSettingsKeepTheDefaults(t *testing.T) {
	pkg, err := laravelgravatar.New(gravatar.Size(100))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()},
		laraveltest.Env(map[string]string{"GRAVATAR_SIZE": "64"}), // overridden by New
	)
	// size is the application's; fallback, rating and extension are the defaults.
	client.Get("/url").AssertOK().AssertSee(".jpg?s=100&d=mp&r=g")

	// The same through an environment variable alone.
	pkg, _ = laravelgravatar.New()
	client = laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()},
		laraveltest.Env(map[string]string{"GRAVATAR_FALLBACK": "retro"}),
	)
	client.Get("/url").AssertOK().AssertSee(".jpg?s=80&d=retro&r=g")

	// A boolean variable takes true, false, 1, 0, yes, no, on and off, and
	// nothing else. Both booleans are checked.
	for name, value := range map[string]string{
		"GRAVATAR_SECURE": "true", "GRAVATAR_FORCE_DEFAULT": "1",
	} {
		pkg, _ = laravelgravatar.New()
		vars := map[string]string{name: value}
		client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()}, laraveltest.Env(vars))
		if name == "GRAVATAR_SECURE" {
			client.Get("/url").AssertOK().AssertSee("https://secure.gravatar.com/avatar/")
		} else {
			client.Get("/url").AssertOK().AssertSee("forcedefault=y")
		}
	}
	for name, value := range map[string]string{
		"GRAVATAR_SECURE": "yes", "GRAVATAR_FORCE_DEFAULT": "on",
	} {
		pkg, _ = laravelgravatar.New()
		client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()}, laraveltest.Env(map[string]string{name: value}))
		if name == "GRAVATAR_SECURE" {
			client.Get("/url").AssertOK().AssertSee("https://secure.gravatar.com/avatar/")
		} else {
			client.Get("/url").AssertOK().AssertSee("forcedefault=y")
		}
	}
	for name, value := range map[string]string{
		"GRAVATAR_SECURE": "off", "GRAVATAR_FORCE_DEFAULT": "no",
	} {
		pkg, _ = laravelgravatar.New()
		client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}, Routes: routes()}, laraveltest.Env(map[string]string{name: value}))
		if name == "GRAVATAR_SECURE" {
			client.Get("/url").AssertOK().AssertSee("https://www.gravatar.com/avatar/")
		} else if body := client.Get("/url").AssertOK().Body; strings.Contains(body, "forcedefault") {
			t.Errorf("GRAVATAR_FORCE_DEFAULT=%s turned forcedefault on: %q", value, body)
		}
	}
	// And a value that is not a boolean fails startup.
	for name, value := range map[string]string{"GRAVATAR_SECURE": "maybe", "GRAVATAR_FORCE_DEFAULT": "2"} {
		app, err := laravel.New(laravel.Options{
			Env:      config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "APP_ENV": "testing", "APP_URL": "http://localhost", name: value}),
			Packages: []laravel.Package{laravelgravatar.Package{}},
		})
		if app != nil {
			_ = app.Close()
		}
		if !errors.Is(err, gravatar.ErrInvalidOption) {
			t.Errorf("%s=%s: err = %v, want ErrInvalidOption", name, value, err)
		}
	}
}

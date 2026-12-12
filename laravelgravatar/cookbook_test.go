package laravelgravatar_test

import (
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/bowerbird-si/laravel-go-gravatar"
	"github.com/bowerbird-si/laravel-go-gravatar/laravelgravatar"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// The cookbook prints a URL beside each recipe. This test runs each recipe
// with exactly the settings the page shows, with no environment variable, and
// asserts the URL the page prints. If one drifts, the page or the test is
// wrong, and either way a reader was about to be misled.
//
// It is one application: the recipes build on each other, as in the page.
func cookbookRoutes(slowBase string) laravel.Routes {
	return laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
		// "Show an avatar in a server-rendered page"
		route.Get("/profile", func(_ *web.Request) *web.Response {
			return web.View("profile", map[string]any{"Email": sampleEmail})
		})
		// The group recipe's template
		route.Get("/groups", func(_ *web.Request) *web.Response {
			return web.View("groups", map[string]any{"Email": sampleEmail})
		})
		// "Build a URL in a handler"
		route.Get("/avatar", func(r *web.Request) *web.Response {
			u, err := laravelgravatar.From(r).URL(r.URL.Query().Get("email"))
			if err != nil {
				return web.Text("") // an invalid address: show your own placeholder
			}
			return web.Redirect(u)
		})
		// "Change a setting for one URL"
		route.Get("/inline", func(r *web.Request) *web.Response {
			u, err := laravelgravatar.URL(r, sampleEmail, gravatar.Size(200))
			if err != nil {
				return web.Fail(err)
			}
			return web.Text(u)
		})
		// "Add a named group": the lookup error is handled before the value is used
		route.Get("/group", func(r *web.Request) *web.Response {
			g, err := laravelgravatar.Group(r, r.URL.Query().Get("name"))
			if err != nil {
				return web.Text("unknown-group")
			}
			u, err := g.URL(sampleEmail)
			if err != nil {
				return web.Fail(err)
			}
			return web.Text(u)
		})
		// "Check whether an avatar exists"
		route.Get("/exists", func(r *web.Request) *web.Response {
			ok, err := laravelgravatar.Exists(r, sampleEmail)
			switch {
			case errors.Is(err, gravatar.ErrRequestTimeout),
				errors.Is(err, gravatar.ErrRequestFailed):
				return web.Text("unreachable")
			case err != nil:
				return web.Text("error")
			case ok:
				return web.Text("yes")
			default:
				return web.Text("no")
			}
		})
		route.Get("/exists-slow", func(r *web.Request) *web.Response {
			ok, err := laravelgravatar.Exists(r, sampleEmail, gravatar.BaseURL(slowBase))
			switch {
			case errors.Is(err, gravatar.ErrRequestTimeout),
				errors.Is(err, gravatar.ErrRequestFailed):
				return web.Text("unreachable")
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

// readCookbook makes the printed templates and expected URLs test inputs.
func readCookbook(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../docs/cookbook.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(doc)
}

func cookbookOutput(t *testing.T, doc, section, prefix string) string {
	t.Helper()
	_, body, ok := strings.Cut(doc, "## "+section+"\n")
	if ok {
		body, _, _ = strings.Cut(body, "\n## ")
		for line := range strings.SplitSeq(body, "\n") {
			if strings.HasPrefix(line, prefix) {
				return strings.ReplaceAll(strings.TrimPrefix(line, "// "), "<hash>", sampleSHA256)
			}
		}
	}
	t.Fatalf("no output beginning with %q in cookbook section %q", prefix, section)
	return ""
}

func cookbookViews(t *testing.T, doc string) fstest.MapFS {
	t.Helper()
	views := fstest.MapFS{}
	for _, name := range []string{"profile.html", "groups.html"} {
		_, after, ok := strings.Cut(doc, "<!-- resources/views/"+name+" -->\n")
		body, _, closed := strings.Cut(after, "\n```")
		if !ok || !closed || body == "" {
			t.Fatalf("missing cookbook view %s", name)
		}
		views[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return views
}

// TestCookbookURLs checks each URL the cookbook prints.
func TestCookbookURLs(t *testing.T) {
	// "Show an avatar in a server-rendered page": only the default group.
	pkg, err := laravelgravatar.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	doc := readCookbook(t)
	views := cookbookViews(t, doc)
	profile := cookbookOutput(t, doc, "Show an avatar in a server-rendered page", `<img src="https://`)
	groupURL := cookbookOutput(t, doc, "Add a named group", "// https://")
	inlineURL := cookbookOutput(t, doc, "Change a setting for one URL", "// https://")
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Views: views, Routes: cookbookRoutes("")},
		laraveltest.Env(map[string]string{}), // no GRAVATAR_* variable is set
	)
	client.Get("/profile").AssertOK().AssertSee(profile)

	// "Add a named group", on the same default group.
	pkg, err = pkg.WithGroup("small", gravatar.Size(40), gravatar.Fallback(gravatar.FallbackIdenticon))
	if err != nil {
		t.Fatalf("WithGroup: %v", err)
	}
	client = laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Views: views, Routes: cookbookRoutes("")},
		laraveltest.Env(map[string]string{}),
	)
	// The group keeps the default group's settings it does not change: host and rating.
	client.Get("/group?name=small").AssertOK().AssertSee(groupURL)
	client.Get("/groups").AssertOK().AssertSee(`<img src="` + html.EscapeString(groupURL) + `">`)
	client.Get("/profile").AssertOK().AssertSee(profile)
	client.Get("/group?name=nope").AssertOK().AssertSee("unknown-group")

	// "Change a setting for one URL": the default rating is g.
	client.Get("/inline").AssertOK().AssertSee(inlineURL)

	// "Build a URL in a handler": a redirect to the default URL, and an empty
	// body for an address that is not valid.
	res := client.Get("/avatar?email=" + sampleEmail)
	wantRedirect := html.UnescapeString(strings.TrimSuffix(strings.TrimPrefix(profile, `<img src="`), `">`))
	if loc := res.Header.Get("Location"); loc != wantRedirect {
		t.Errorf("Location = %q", loc)
	}
	client.Get("/avatar?email=not-an-address").AssertOK().AssertSee("")

	// "Check whether an avatar exists": true, then false, through a stand-in.
	probe := &scriptedDoer{statuses: []int{http.StatusOK, http.StatusNotFound}}
	pkg2, err := laravelgravatar.New(gravatar.HTTPClient(probe))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client = laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg2}, Routes: cookbookRoutes("")},
		laraveltest.Env(map[string]string{}),
	)
	client.Get("/exists").AssertOK().AssertSee("yes")
	client.Get("/exists").AssertOK().AssertSee("no")
}

// TestCookbookMirror checks the mirror recipe: the hash is a path segment of
// its own under the configured prefix.
func TestCookbookMirror(t *testing.T) {
	pkg, err := laravelgravatar.New(gravatar.Secure(false), gravatar.BaseURL("https://avatars.example.com/avatar"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Routes: cookbookRoutes("")},
		laraveltest.Env(map[string]string{}),
	)
	want := cookbookOutput(t, readCookbook(t), "Use a mirror or a test server", "https://")
	if got := client.Get("/avatar?email=" + sampleEmail).Header.Get("Location"); got != want {
		t.Errorf("mirror URL = %q, want %q", got, want)
	}
}

// TestCookbookExistsUnreachable checks the recipe's unreachable branch: a
// server that never answers is reported as unreachable, never as "no avatar".
func TestCookbookExistsUnreachable(t *testing.T) {
	// A loopback server that answers nothing until the request is cancelled.
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()

	pkg, err := laravelgravatar.New(
		gravatar.BaseURL(slow.URL+"/avatar"), gravatar.Timeout(300*time.Millisecond))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := laraveltest.New(t,
		laravel.Options{Packages: []laravel.Package{pkg}, Routes: cookbookRoutes(slow.URL + "/avatar")},
		laraveltest.Env(map[string]string{}),
	)
	client.Get("/exists-slow").AssertOK().AssertSee("unreachable")
}

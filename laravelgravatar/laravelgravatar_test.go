package laravelgravatar_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/bowerbird-si/laravel-go-gravatar"
	"github.com/bowerbird-si/laravel-go-gravatar/laravelgravatar"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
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
				if errors.Is(err, laravelgravatar.ErrUnknownGroup) {
					return web.Text("unknown-group")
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
			case errors.Is(err, context.DeadlineExceeded):
				return web.Text("deadline")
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
			case errors.Is(err, context.DeadlineExceeded):
				return web.Text("deadline")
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

func TestLaravelRouteViewGroupsAndExistsFake(t *testing.T) {
	pkg, err := laravelgravatar.New(gravatar.Size(120), gravatar.Secure(true))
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

	fake := httpclienttest.New(client).
		PreventStrayRequests().
		Respond("https://secure.gravatar.com/avatar/"+sampleSHA256+"*", httpclienttest.Status(http.StatusOK)).
		Respond("https://secure.gravatar.com/avatar/*", httpclienttest.Status(http.StatusNotFound))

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

	// Exists sends HEAD with d=404 and without forcedefault, through the app's httpclient.
	client.Get("/exists?email=" + sampleEmail).AssertOK().AssertSee("yes")
	client.Get("/exists?email=missing@example.com").AssertOK().AssertSee("no")

	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == http.MethodHead &&
			req.URL == "https://secure.gravatar.com/avatar/"+sampleSHA256+".jpg?s=120&d=404&r=pg" &&
			req.Header.Get("User-Agent") == "laravel-go-gravatar"
	})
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
		if strings.Contains(err.Error(), "super-secret-password") {
			t.Fatalf("case %d: startup error leaked the secret: %v", i, err)
		}
	}
}

func TestWithGroupValidation(t *testing.T) {
	var base laravelgravatar.Package
	for _, name := range []string{"", "default"} {
		if _, err := base.WithGroup(name, gravatar.Size(50)); !errors.Is(err, gravatar.ErrInvalidOption) {
			t.Fatalf("WithGroup(%q): err = %v, want ErrInvalidOption", name, err)
		}
	}
	if _, err := base.WithGroup("bad", gravatar.Size(99999)); !errors.Is(err, gravatar.ErrInvalidOption) {
		t.Fatalf("WithGroup(bad option): err = %v, want ErrInvalidOption", err)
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

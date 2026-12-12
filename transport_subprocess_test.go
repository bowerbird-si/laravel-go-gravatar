package gravatar

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProbeWithEarlyDefaultTransportReplacement(t *testing.T) {
	// Keep any module downloads and go.sum writes out of the source tree.
	fixture := t.TempDir()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(fixture, os.DirFS("testdata/early-transport")); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(fixture, "go.mod")
	src, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, []byte(strings.Replace(string(src), "../..", strconv.Quote(filepath.ToSlash(root)), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", "-p", "4", "-mod=mod", ".")
	cmd.Dir = fixture
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("early transport fixture: %v\n%s", err, out)
	}
}

// A fresh process is needed for each case because net/http caches its first
// environment-proxy lookup for the process.
func TestProbeEnvironmentProxy(t *testing.T) {
	if mode := os.Getenv("GRAVATAR_TEST_PROXY_MODE"); mode != "" {
		checkEnvironmentProxy(t, mode)
		return
	}
	for _, mode := range []string{"proxy", "bypass", "dotted proxy address"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProbeEnvironmentProxy$")
			cmd.Env = append(os.Environ(), "GRAVATAR_TEST_PROXY_MODE="+mode,
				"NO_PROXY=", "no_proxy=", "REQUEST_METHOD=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("proxy subprocess: %v\n%s", err, out)
			}
		})
	}
}

func checkEnvironmentProxy(t *testing.T, mode string) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.Host != "192.0.2.41" || r.URL.Scheme != "http" {
			t.Errorf("proxy received %s %s (host %q)", r.Method, r.URL, r.Host)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()

	proxyURL := proxy.URL
	if mode == "dotted proxy address" {
		proxyURL = strings.Replace(proxyURL, "127.0.0.1:", "127.0.0.1.:", 1)
		old := net.DefaultResolver
		net.DefaultResolver = &net.Resolver{
			PreferGo: true,
			Dial: func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("test resolver has no such name")
			},
		}
		defer func() { net.DefaultResolver = old }()
	}
	t.Setenv("HTTP_PROXY", proxyURL)
	t.Setenv("http_proxy", "")
	if mode == "bypass" {
		t.Setenv("NO_PROXY", "192.0.2.41")
	}
	const base = "http://192.0.2.41"
	g, err := New(BaseURL(base), Timeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if mode == "bypass" {
		req, err := http.NewRequest(http.MethodHead, base, nil)
		if err != nil {
			t.Fatal(err)
		}
		selected, err := defaultHTTPClient.Transport.(*http.Transport).Proxy(req)
		if err != nil || selected != nil {
			t.Fatalf("NO_PROXY selected %v, %v", selected, err)
		}
		return
	}
	ok, err := g.Exists(t.Context(), sampleEmail)
	if mode == "dotted proxy address" {
		if ok || !errors.Is(err, ErrRequestFailed) {
			t.Fatalf("probe through a dotted proxy address = %v, %v; want a lookup failure", ok, err)
		}
	} else if !ok || err != nil {
		t.Fatalf("probe through the configured proxy = %v, %v; want true", ok, err)
	}
}

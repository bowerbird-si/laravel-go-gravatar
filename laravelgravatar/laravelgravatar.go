// Package laravelgravatar integrates [github.com/bowerbird-si/laravel-go-gravatar]
// with Laravel for Go: application-wide configuration from GRAVATAR_* environment
// variables and functional options, named config groups, request-scoped helpers,
// outgoing HTTP integration via go.laravel.com/httpclient, and a gravatar view
// function for html/template.
//
// Equivalent to PHP Creativeorange\Gravatar\GravatarServiceProvider and
// Creativeorange\Gravatar\Facades\Gravatar.
//
// Note that Laravel's httpclient logs and tracing spans retain the avatar hash
// digest in the outgoing request path even when query parameters are redacted.
//
// Community package, not affiliated with Laravel.
package laravelgravatar

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bowerbird-si/laravel-go-gravatar"
	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
)

// Package installs Gravatar defaults, named configuration groups, and the
// gravatar view function on a Laravel for Go application. Its zero value
// installs the upstream defaults plus any GRAVATAR_* environment variables.
//
// Package values are immutable: [Package.WithGroup] returns a copy.
type Package struct {
	defaultOpts []gravatar.Option
	groups      map[string][]gravatar.Option
}

type service struct {
	defaultGravatar gravatar.Gravatar
	groups          map[string]gravatar.Gravatar
}

// New creates a Package with application-wide default options applied over
// built-in defaults and GRAVATAR_* environment variables.
func New(opts ...gravatar.Option) (Package, error) {
	if _, err := gravatar.New(opts...); err != nil {
		return Package{}, err
	}
	return Package{
		defaultOpts: slices.Clone(opts),
	}, nil
}

// WithGroup returns a copy of p with a named configuration group layered over
// the default group, like a named array in PHP's config/gravatar.php.
//
// A group name is 1 to 64 ASCII letters, digits, hyphens, or underscores, and
// case-sensitive: "small-secure" and "Small-Secure" are two groups. "default"
// names the default group, so it cannot be given to another, and neither can
// an empty name; both are [gravatar.ErrInvalidGroupName]. PHP reads a group
// with Laravel's dot notation, so a name such as "profile.thumbnail" reaches
// into a nested array there. Go keeps names flat and refuses the dot.
func (p Package) WithGroup(name string, opts ...gravatar.Option) (Package, error) {
	if err := gravatar.ValidGroupName(name); err != nil {
		return Package{}, err
	}
	if _, err := gravatar.New(opts...); err != nil {
		return Package{}, err
	}
	nextGroups := make(map[string][]gravatar.Option, len(p.groups)+1)
	for k, v := range p.groups {
		nextGroups[k] = slices.Clone(v)
	}
	nextGroups[name] = slices.Clone(opts)
	return Package{
		defaultOpts: slices.Clone(p.defaultOpts),
		groups:      nextGroups,
	}, nil
}

// Register resolves GRAVATAR_* environment settings, builds the default and
// named groups, registers the Gravatar service on app, and installs the
// gravatar template function.
//
// Precedence from lowest to highest: built-in defaults < Laravel httpclient
// transport < GRAVATAR_* environment variables < New options < WithGroup
// options < per-call options.
func (p Package) Register(app *laravel.Registrar) error {
	envOpts, err := optionsFromEnv(app.Env())
	if err != nil {
		return err
	}

	baseOpts := make([]gravatar.Option, 0, 1+len(envOpts)+len(p.defaultOpts))
	baseOpts = append(baseOpts, gravatar.HTTPClient(laravelDoer{}))
	baseOpts = append(baseOpts, envOpts...)
	baseOpts = append(baseOpts, p.defaultOpts...)

	defaultG, err := gravatar.New(baseOpts...)
	if err != nil {
		return err
	}

	resolvedGroups := make(map[string]gravatar.Gravatar, len(p.groups))
	for name, groupOpts := range p.groups {
		if name == "" || name == "default" {
			return fmt.Errorf("%w: group name %q is reserved or empty", gravatar.ErrInvalidOption, name)
		}
		g, err := defaultG.With(groupOpts...)
		if err != nil {
			return fmt.Errorf("laravelgravatar: group %q: %w", name, err)
		}
		resolvedGroups[name] = g
	}

	svc := service{
		defaultGravatar: defaultG,
		groups:          maps.Clone(resolvedGroups),
	}

	app.Services(svc)
	app.ViewFuncs(func(context.Context) template.FuncMap {
		return template.FuncMap{
			"gravatar": svc.viewGravatar,
		}
	})
	return nil
}

func (s service) group(name string) (gravatar.Gravatar, error) {
	// "default" names the default group, as it does in PHP. An empty name is
	// not a group at all: PHP throws a TypeError for it, and no group can be
	// defined under it, so it is reported as unknown like any other missing
	// name.
	if name == "default" {
		return s.defaultGravatar, nil
	}
	g, ok := s.groups[name]
	if !ok {
		// The name is not repeated: a template can pass anything as a group
		// name, and an error ends up in a log. ErrUnknownGroup is enough for
		// the application to look the name up itself.
		return gravatar.Gravatar{}, gravatar.ErrUnknownGroup
	}
	return g, nil
}

func (s service) viewGravatar(email string, group ...string) (string, error) {
	switch len(group) {
	case 0:
		return s.defaultGravatar.URL(email)
	case 1:
		g, err := s.group(group[0])
		if err != nil {
			return "", err
		}
		return g.URL(email)
	default:
		return "", fmt.Errorf("%w: gravatar view function accepts at most one group name", gravatar.ErrInvalidOption)
	}
}

// From returns the default [gravatar.Gravatar] installed on ctx's Laravel
// application. Like [laravel.ServicesOf], it panics if ctx has no application
// scope or if [Package] was not registered.
func From(ctx context.Context) gravatar.Gravatar {
	return laravel.ServicesOf[service](ctx).defaultGravatar
}

// Group returns the named configuration group installed on ctx's Laravel
// application. Passing "default" returns the default group. Any other name
// that matches no group, an empty one included, returns [gravatar.ErrUnknownGroup],
// as PHP fails for a name that is not configured. Like [From], it panics if ctx
// has no application scope or [Package] was not registered.
func Group(ctx context.Context, name string) (gravatar.Gravatar, error) {
	return laravel.ServicesOf[service](ctx).group(name)
}

// URL builds a Gravatar URL using the application's default group with optional
// per-call overrides (equivalent to PHP Gravatar::get($email, [...])).
func URL(ctx context.Context, email string, opts ...gravatar.Option) (string, error) {
	g, err := From(ctx).With(opts...)
	if err != nil {
		return "", err
	}
	return g.URL(email)
}

// Exists checks whether a Gravatar exists for email using the application's
// default group with optional per-call overrides (equivalent to PHP
// Gravatar::exists($email)). By default it sends requests through the
// application's go.laravel.com/httpclient so httpclienttest fakes intercept it.
func Exists(ctx context.Context, email string, opts ...gravatar.Option) (bool, error) {
	g, err := From(ctx).With(opts...)
	if err != nil {
		return false, err
	}
	return g.Exists(ctx, email)
}

type laravelDoer struct{}

func (laravelDoer) Do(req *http.Request) (*http.Response, error) {
	// The application's HTTP client carries its settings: a global
	// Authorization header, query parameters, base URL, parameters and
	// BeforeSending hooks. None of them may reach Gravatar, so a hook that
	// runs last resets the request to exactly the probe this package built.
	want := *req.URL
	wantHeader := req.Header.Clone()
	client := httpclient.UserAgent(req.Header.Get("User-Agent")).
		CheckRedirect(func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}).
		RetryWhen(func(error, int) bool {
			return false
		}).
		BeforeSending(func(sent *http.Request) error {
			*sent.URL = want
			sent.Header = wantHeader.Clone()
			sent.Host = ""
			return nil
		})

	resp, err := client.Stream(req.Context(), req.Method, req.URL.String())
	if err != nil {
		var statusErr *httpclient.StatusError
		if errors.As(err, &statusErr) && statusErr.Response != nil {
			return &http.Response{
				StatusCode: statusErr.Response.Status,
				Header:     statusErr.Response.Header,
				Body:       http.NoBody,
				Request:    req,
			}, nil
		}
		return nil, err
	}
	return resp, nil
}

func optionsFromEnv(env *config.Env) ([]gravatar.Option, error) {
	if env == nil {
		return nil, nil
	}
	var opts []gravatar.Option

	if raw, ok := env.Lookup("GRAVATAR_SIZE"); ok {
		px, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_SIZE must be an integer", gravatar.ErrInvalidOption)
		}
		opt := gravatar.Size(px)
		if _, err := gravatar.New(opt); err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_SIZE out of range", gravatar.ErrInvalidOption)
		}
		opts = append(opts, opt)
	}

	if raw, ok := env.Lookup("GRAVATAR_FALLBACK"); ok {
		// "none" leaves the d parameter out, since an empty value counts as unset.
		var opt gravatar.Option
		if strings.EqualFold(raw, "none") {
			opt = gravatar.NoFallback()
		} else {
			opt = gravatar.Fallback(raw)
			if _, err := gravatar.New(opt); err != nil {
				return nil, fmt.Errorf("%w: GRAVATAR_FALLBACK is not a default image or an http(s) URL", gravatar.ErrInvalidOption)
			}
		}
		opts = append(opts, opt)
	}

	if raw, ok := env.Lookup("GRAVATAR_SECURE"); ok {
		on, err := parseEnvBool(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_SECURE must be a boolean", gravatar.ErrInvalidOption)
		}
		opts = append(opts, gravatar.Secure(on))
	}

	if raw, ok := env.Lookup("GRAVATAR_BASE_URL"); ok {
		opt := gravatar.BaseURL(raw)
		if _, err := gravatar.New(opt); err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_BASE_URL is invalid", gravatar.ErrInvalidOption)
		}
		opts = append(opts, opt)
	}

	if raw, ok := env.Lookup("GRAVATAR_MAX_RATING"); ok {
		val := raw
		if strings.EqualFold(val, "none") {
			val = ""
		}
		opt := gravatar.MaxRating(gravatar.Rating(val))
		if _, err := gravatar.New(opt); err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_MAX_RATING is invalid", gravatar.ErrInvalidOption)
		}
		opts = append(opts, opt)
	}

	if raw, ok := env.Lookup("GRAVATAR_FORCE_DEFAULT"); ok {
		on, err := parseEnvBool(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_FORCE_DEFAULT must be a boolean", gravatar.ErrInvalidOption)
		}
		opts = append(opts, gravatar.ForceDefault(on))
	}

	if raw, ok := env.Lookup("GRAVATAR_EXTENSION"); ok {
		val := raw
		if strings.EqualFold(val, "none") {
			val = ""
		}
		opt := gravatar.Extension(val)
		if _, err := gravatar.New(opt); err != nil {
			return nil, fmt.Errorf("%w: GRAVATAR_EXTENSION is invalid", gravatar.ErrInvalidOption)
		}
		opts = append(opts, opt)
	}

	if raw, ok := env.Lookup("GRAVATAR_HASH"); ok {
		switch strings.ToLower(raw) {
		case "sha256":
			opts = append(opts, gravatar.HashAlgorithm(gravatar.SHA256))
		case "md5":
			opts = append(opts, gravatar.HashAlgorithm(gravatar.MD5))
		default:
			return nil, fmt.Errorf("%w: GRAVATAR_HASH must be sha256 or md5", gravatar.ErrInvalidOption)
		}
	}

	if raw, ok := env.Lookup("GRAVATAR_TIMEOUT"); ok {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 0 {
			return nil, fmt.Errorf("%w: GRAVATAR_TIMEOUT must be a non-negative Go duration", gravatar.ErrInvalidOption)
		}
		opts = append(opts, gravatar.Timeout(d))
	}

	return opts, nil
}

func parseEnvBool(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, errors.New("invalid bool")
	}
}

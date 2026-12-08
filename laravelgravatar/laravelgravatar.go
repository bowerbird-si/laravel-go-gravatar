// Package laravelgravatar integrates [github.com/bowerbird-si/laravel-go-gravatar]
// with Laravel for Go: application-wide configuration from GRAVATAR_* environment
// variables and functional options, named config groups, request-scoped helpers,
// and a gravatar view function for html/template.
//
// Equivalent to PHP Creativeorange\Gravatar\GravatarServiceProvider and
// Creativeorange\Gravatar\Facades\Gravatar.
//
// The existence probe does not use the application's HTTP client. That client
// carries the application's global headers, query parameters and hooks, and
// none of them may reach Gravatar. So httpclienttest fakes do not intercept
// the probe: a test supplies its own client with gravatar.HTTPClient, which is
// also how an application routes the probe through a proxy.
//
// Community package, not affiliated with Laravel.
package laravelgravatar

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bowerbird-si/laravel-go-gravatar"
	"go.laravel.com"
	"go.laravel.com/config"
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
// Precedence from lowest to highest: built-in defaults < GRAVATAR_* environment
// variables < New options < WithGroup options < per-call options.
func (p Package) Register(app *laravel.Registrar) error {
	envOpts, err := optionsFromEnv(app.Env())
	if err != nil {
		return err
	}

	// The probe is isolated: it does not go through the application's HTTP
	// client, whose global headers, query parameters and hooks are the
	// application's own and must not reach Gravatar. An application that
	// needs to route the probe, through a proxy or a test fake, passes
	// gravatar.HTTPClient to New.
	baseOpts := make([]gravatar.Option, 0, len(envOpts)+len(p.defaultOpts))
	baseOpts = append(baseOpts, envOpts...)
	baseOpts = append(baseOpts, p.defaultOpts...)

	defaultG, err := gravatar.New(baseOpts...)
	if err != nil {
		return err
	}

	resolvedGroups := make(map[string]gravatar.Gravatar, len(p.groups))
	for name, groupOpts := range p.groups {
		// WithGroup has already checked the name and the options, so both
		// errors below are unreachable through the public constructors. They
		// stay as guards, and neither repeats the name: a group name can be
		// anything, and an error ends up in a log.
		if err := gravatar.ValidGroupName(name); err != nil {
			return err
		}
		g, err := defaultG.With(groupOpts...)
		if err != nil {
			return err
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
// Gravatar::exists($email)). The request is sent by the package's own client,
// not the application's HTTP client, so none of the application's global
// headers, query parameters or hooks reach Gravatar. To test it, or to route
// it through a proxy, pass gravatar.HTTPClient to New.
func Exists(ctx context.Context, email string, opts ...gravatar.Option) (bool, error) {
	g, err := From(ctx).With(opts...)
	if err != nil {
		return false, err
	}
	return g.Exists(ctx, email)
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

# Laravel for Go

The `laravelgravatar` subpackage sets up Gravatar for a whole Laravel for Go app, with named groups and a view function.

## Register the package

```go
import (
	"github.com/bowerbird-si/laravel-go-gravatar"
	"github.com/bowerbird-si/laravel-go-gravatar/laravelgravatar"
	"go.laravel.com"
)

pkg, err := laravelgravatar.New(gravatar.Secure(true))
if err != nil {
	log.Fatal(err)
}

laravel.Run(laravel.Options{
	Packages: []laravel.Package{pkg},
	// Routes, Views, …
})
```

The options you pass to `laravelgravatar.New` are the app's defaults. `laravelgravatar.Package{}`
installs the plain defaults plus any `GRAVATAR_*` variables.

PHP finds the provider through Composer and publishes `config/gravatar.php` with `vendor:publish`.
Neither exists here: listing the package is the registration, and the variables and options are the
configuration. List the package once per app: a second entry makes `laravel.New` return an error about two packages registering the same service.
Every `Gravatar` value is immutable, so PHP's shared instance, whose stored fallback leaks from one call
to the next, has no counterpart.

## Environment variables

The package reads these when the app starts:

| Variable | Values | Default |
| --- | --- | --- |
| `GRAVATAR_SIZE` | An integer from 0 to 2048; 0 leaves `s` out | 80 |
| `GRAVATAR_FALLBACK` | A default image, `404`, a URL, or `none` | `mp` |
| `GRAVATAR_SECURE` | `true`/`false`, `1`/`0`, `yes`/`no`, `on`/`off` | `false` |
| `GRAVATAR_MAX_RATING` | `g`, `pg`, `r`, `x`, or `none` | `g` |
| `GRAVATAR_FORCE_DEFAULT` | A boolean, as for `GRAVATAR_SECURE` | `false` |
| `GRAVATAR_EXTENSION` | `jpg`, `jpeg`, `png`, `gif`, `webp`, or `none` | `jpg` |
| `GRAVATAR_HASH` | `sha256` or `md5` | `sha256` |
| `GRAVATAR_BASE_URL` | An absolute `http` or `https` URL | `https://www.gravatar.com/avatar/` |
| `GRAVATAR_TIMEOUT` | A Go duration such as `2s`; `0s` turns the limit off | `5s` |

`none` (in any case) leaves the parameter out. It stands in for PHP's empty or `null` setting, because
Laravel for Go treats an empty variable as unset.

The values follow the same rules as the options in [Options](options.md). An invalid value stops the app
at startup with an error matching `gravatar.ErrInvalidOption`; the message names the variable, not its
value.

Settings apply in this order, each overriding the one before:

1. the built-in defaults;
2. `GRAVATAR_*` variables;
3. options passed to `laravelgravatar.New`;
4. options passed to `WithGroup`, for that group;
5. options passed to `laravelgravatar.URL` or `laravelgravatar.Exists`, for that call.

## Named groups

PHP's `config/gravatar.php` can hold named arrays of settings besides `default`. In Go, add them with
`WithGroup`:

```go
pkg, err := laravelgravatar.New(gravatar.Secure(true))
if err != nil {
	log.Fatal(err)
}
pkg, err = pkg.WithGroup("small", gravatar.Size(40), gravatar.Fallback(gravatar.FallbackIdenticon))
if err != nil {
	log.Fatal(err)
}
```

A group starts from the app's defaults and overrides only what you give it: `small` above is secure,
40 pixels, with the identicon fallback. `WithGroup` returns a copy of the package. The names `""` and
`default` are reserved and return `gravatar.ErrInvalidOption`. Group names are case-sensitive.

## In handlers

Each helper takes the request's context; a `*web.Request` is one.

```go
route.Get("/profile", func(r *web.Request) *web.Response {
	url, err := laravelgravatar.URL(r, user.Email)                     // the app's defaults
	large, err := laravelgravatar.URL(r, user.Email, gravatar.Size(400)) // one call's override
	small, err := laravelgravatar.Group(r, "small")                     // a named group
	ok, err := laravelgravatar.Exists(r, user.Email)                    // see "Testing Exists"
	// …
})
```

| Helper | Returns |
| --- | --- |
| `laravelgravatar.From(ctx)` | The app's default `gravatar.Gravatar` |
| `laravelgravatar.Group(ctx, name)` | A named group; `""` or `"default"` give the defaults; an unknown name is `gravatar.ErrUnknownGroup` |
| `laravelgravatar.URL(ctx, email, opts...)` | A URL with the defaults plus `opts` |
| `laravelgravatar.Exists(ctx, email, opts...)` | An existence check with the defaults plus `opts` |

`From` and `Group` panic when `ctx` has no application or the package isn't registered, as Laravel for
Go's service lookup does.

## In views

The package adds one view function:

```html
<img src="{{gravatar .Email}}" alt="">
<img src="{{gravatar .Email "small"}}" alt="">
```

It returns the URL as a plain string, so `html/template` escapes it like any other value. An invalid
address or an unknown group fails the template with the error.

There is no view function for `Exists`: rendering a template should not make network calls. Check in
the handler and pass the result in the view data.

## Testing Exists

`Exists` sends its request through the application's HTTP client, `go.laravel.com/httpclient`, with
redirects and retries off. `httpclienttest` fakes answer it, so tests don't reach Gravatar:

```go
client := laraveltest.New(t, laravel.Options{
	Packages: []laravel.Package{pkg},
	Routes:   routes,
})

fake := httpclienttest.New(client).
	PreventStrayRequests().
	Respond("https://secure.gravatar.com/avatar/"+knownHash+"*", httpclienttest.Status(http.StatusOK)).
	Respond("https://secure.gravatar.com/avatar/*", httpclienttest.Status(http.StatusNotFound))

// … request a route that calls laravelgravatar.Exists …

fake.AssertSent(func(req *httpclienttest.Request) bool {
	return req.Method == http.MethodHead
})
```

Set `GRAVATAR_*` variables in a test with `laraveltest.Env(map[string]string{…})`.

The application's HTTP client logs and traces keep the request path, which contains the address's
hash, even when query parameters are redacted.

Next: [Migrating from PHP](migrating-from-php.md).

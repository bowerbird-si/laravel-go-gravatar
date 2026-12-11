# laravel-go-gravatar

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-gravatar/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-gravatar/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-gravatar) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-gravatar/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20404%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`creativeorange/gravatar`](https://github.com/brainpink/gravatar): build Gravatar avatar URLs
from an email address and check whether an avatar exists. It works on its own in any Go program, and a
`laravelgravatar` subpackage adds configuration, named groups and a `gravatar` view function for Laravel
for Go.

It follows creativeorange/gravatar 1.0.26, and its tests compare the output with fixtures that the PHP
package generates. Where it differs from PHP, it says so below.

**Status:** alpha, version 0.2.0.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-gravatar@v0.2.0
```

```go
package gravatar_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-gravatar"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	g, err := gravatar.New(gravatar.Size(200), gravatar.Secure(true))
	if err != nil {
		log.Fatal(err)
	}

	url, err := g.URL("Someone@Example.com")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(url)
	// Output:
	// https://secure.gravatar.com/avatar/72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab.jpg?s=200&d=mp&r=g
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it. The address is
lowercased before hashing, so `Someone@Example.com` and `someone@example.com` give the same URL.

To check whether someone has an avatar, call `Exists`. It sends one HTTP `HEAD` request to Gravatar:

```go
ok, err := g.Exists(ctx, "someone@example.com")
// ok is true for 200, false for 404; err is set for anything else
```

In a Laravel for Go app, register the package, add a named group, and use the view function. This
snippet compiles inside an app but doesn't run on its own:

```go
pkg, err := laravelgravatar.New(gravatar.Secure(true))
if err != nil {
	log.Fatal(err)
}
pkg, err = pkg.WithGroup("small", gravatar.Size(40), gravatar.Fallback(gravatar.FallbackIdenticon))
if err != nil {
	log.Fatal(err)
}

laravel.Run(laravel.Options{
	Packages: []laravel.Package{pkg},
	// Routes, Views, …
})
```

```html
<img src="{{gravatar .Email}}" alt="">
<img src="{{gravatar .Email "small"}}" alt="">
```

See [Laravel for Go](docs/laravel.md) for the `GRAVATAR_*` variables and testing `Exists` with fakes.

## PHP parity

<!-- kit:parity -->
Follows [creativeorange/gravatar](https://github.com/brainpink/gravatar) 1.0.26 (commit `3789de373029`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 32 | 14 | 18 | 0 | 404 | 2026-12-05 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-gravatar/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

Each item is a `diverged` row in [`parity.toml`](parity.toml), checked against PHP's own output.

### State between calls

- **No sticky fallback.** PHP stores the fallback on a shared singleton, so `fallback('retro')->get()`
  leaks `d=retro` into every later call. After one `get()`, a later `exists()` probes with `d=mp`
  instead of `d=404` and never reports a missing avatar. A Go `Gravatar` value is immutable; `With`
  returns a copy.

### `Exists`

- **Transport.** PHP's `exists()` uses `@get_headers()`: a `GET` that follows redirects, sets no
  timeout of its own and reads with PHP's `default_socket_timeout`, 60 seconds per read by default, and
  a network failure returns the same `false`
  as a missing avatar. Go makes a `HEAD` request with a 5 second default limit and redirects disabled,
  and returns an error for a failed request. With its own client one call is one request: it keeps no
  connection alive. A client you supply with `HTTPClient` keeps its own redirect and retry policy.
- **Status.** PHP searches the first status line for the text `200` and returns its offset, so a `5200`
  counts as found and a `500` as missing. Go returns `(true, nil)` for 200, `(false, nil)` for 404, and
  `ErrUnexpectedStatus` for any other status.
- **`forceDefault`.** PHP keeps `forcedefault=y` in the probe, so with `forceDefault` on, every address
  answers 404. Go leaves `forcedefault` out of the probe.

A 404 also covers an avatar that exists but is rated above the configured maximum rating, in both.

### Email validation

- **Different from PHP in both directions, and neither a subset of the other.** PHP applies Laravel's
  `required|email` rule, which only asks whether `egulias/email-validator`'s parser finds no error.
  PHP lets through an embedded NUL byte (the only control character it takes), comments such as
  `a(b)c`, a backslash-escaped `@`, domain literals such as `postmaster@[127.0.0.1]`, fullwidth digits
  and the dot alternatives, a domain label with a hyphen in the third or fourth position, and a
  no-break or ideographic space around the address. An ASCII space or tab fails in both.
- **More permissive on what PHP's lexer cannot parse.** PHP cannot parse a quoted string that does not
  end the local part, and has a bug with long labels. Go follows the RFC, so it accepts a quoted string
  anywhere among the atoms so long as it starts one, such as a local part `"a".b`; an empty quoted string
  glued to the end of an atom; a quoted string ending in an escaped backslash; a quoted emoji; and a
  63-byte domain label that follows another label, which PHP rejects for a bug
  ([egulias/EmailValidator#417](https://github.com/egulias/EmailValidator/issues/417)).
- **`Hash` validates.** PHP's private `hashEmail()` hashes anything. `Hash` validates the address
  first and returns `ErrInvalidEmail` for an invalid one, like `URL` and `Exists`.

Before hashing, Go applies PHP's `strtolower(trim($email))`: it lowercases ASCII letters only, so
`JÖRG@EXAMPLE.COM` hashes as `jÖrg@example.com`, as in PHP. Validation runs on the address as given,
before that trim. See [Email validation](docs/email-validation.md) for every case, each checked against
PHP 8.5.12.

### Options

- **Fallback is a closed list, checked in one place.** PHP's fluent `fallback()` runs its own check: it
  silently ignores a value it doesn't recognise, rejects `'404'`, and its URL check accepts
  `javascript:`, `file:`, `ftp:`, user information and malformed URLs. A fallback set in the
  configuration skips even that and is sent as it is, so `mm` stays `mm`. Go's `Fallback` accepts the seven
  Gravatar default images (`mm` becomes `mp`), `404`, or an `http`/`https` URL with a host and a path;
  anything else, including `""`, is `ErrInvalidFallback`. Gravatar has added default images since, such
  as `initials` and `color`; Go rejects them, so use a URL fallback instead. See
  [Fallbacks](docs/fallbacks.md).
- **Size.** PHP sends any integer. `Size` takes 0, which leaves `s` out, or 1 to 2048; anything else is
  `ErrInvalidSize`.
- **Rating.** PHP silently drops an unknown rating such as `PG` and turns `true` into `r=1`. `MaxRating`
  takes exactly `g`, `pg`, `r` or `x`, or `""` to leave `r` out; anything else is `ErrInvalidRating`.
- **Extension.** PHP appends any string to the URL path, so `.png` became `..png` and a crafted value
  could add path segments or a query string. `Extension` takes `jpg`, `jpeg`, `png`, `gif` or `webp` in
  any case and writes it in lower case, or `""` to leave it out; a leading dot or anything else is
  `ErrInvalidExtension`.
- **Empty query.** PHP always writes `?`, even with no parameters. A Go URL with no parameters has no
  `?`: it ends at the extension, or at the hash when the extension is left out too.
- **Booleans.** PHP turns `secure` and `forceDefault` on only for the literal `true`: `1` and `'true'`
  leave them off. In Go they are typed booleans, and `GRAVATAR_SECURE=1` turns the setting on.

### Laravel

- **No facade.** `laravelgravatar.From`, `Group`, `URL` and `Exists` take the request's context instead
  of a static facade.
- **Configuration and registration.** There is no `vendor:publish` and no Composer discovery: the
  application lists `laravelgravatar.Package` in `laravel.Options.Packages`. Settings come from
  `GRAVATAR_*` environment variables and options in code, each setting over its built-in default;
  named groups are defined with `WithGroup` instead of a `config/gravatar.php` array. A `gravatar`
  view function replaces the facade in templates. PHP is coarser here: a published `default` group
  replaces the shipped one whole, so a key the file leaves out is absent, while Go fills in the
  default for every setting you do not give.
- **No shared instance.** PHP's provider registers one `Gravatar` that every call shares. Go hands out
  immutable values, so no request can change what another one sees.
- **Group names are plain identifiers.** PHP finds a group with `config('gravatar.' . $name)`, so a key
  with a space in it works and a dotted name reaches into a nested key. Go accepts only 1 to 64 ASCII
  letters, digits, `_` or `-`, and not `default`: `WithGroup` refuses any other name. An empty name
  looks up no group, as PHP throws for it.
- **The probe is isolated.** `laravelgravatar.Exists` does not use the application's HTTP client, so a
  global `Authorization` header, query parameters or hooks configured for the application's own API
  calls never reach Gravatar. Pass `gravatar.HTTPClient` to route the probe, or to test it.

### Only in Go

`HashAlgorithm(gravatar.MD5)` to hash an address the legacy way, for callers whose stored hashes are
MD5 (Gravatar served them when checked, without documenting that it will), `BaseURL` for a mirror or a test
server, `HTTPClient` to send `Exists` through your own client, and `Timeout` to bound it.

## Installation and configuration

```sh
go get github.com/bowerbird-si/laravel-go-gravatar@v0.2.0
```

The [guide](docs/index.md) covers [getting started](docs/getting-started.md), [options](docs/options.md),
[fallbacks](docs/fallbacks.md), [email validation](docs/email-validation.md),
[checking that an avatar exists](docs/exists.md), [Laravel for Go](docs/laravel.md) and
[migrating from PHP](docs/migrating-from-php.md).

Options, passed to `gravatar.New` or `g.With`:

| Option | What | Default |
| --- | --- | --- |
| `Size(px)` | Avatar size in pixels, `s`; 0 leaves it out | 80 |
| `Fallback(value)` | Default image, `404` or a URL, `d` | `mp` |
| `NoFallback()` | Leave `d` out | |
| `Secure(on)` | Use `https://secure.gravatar.com/avatar/` | off: `https://www.gravatar.com/avatar/` |
| `BaseURL(u)` | Another avatar host, such as a mirror or a test server | |
| `MaxRating(r)` | Maximum rating `g`, `pg`, `r` or `x`, `r`; `""` leaves it out | `g` |
| `ForceDefault(on)` | Always show the default image, `forcedefault=y` | off |
| `Extension(ext)` | File extension after the hash; `""` leaves it out | `jpg` |
| `HashAlgorithm(a)` | `gravatar.SHA256` or `gravatar.MD5` | `SHA256` |
| `HTTPClient(d)` | The client `Exists` sends its request with | built-in, redirects off |
| `Timeout(d)` | Time limit for each `Exists` call; 0 turns it off | 5s |

Environment variables, read by `laravelgravatar` when the app starts:

| Variable | What | Default |
| --- | --- | --- |
| `GRAVATAR_SIZE` | Integer, 0 to 2048 | 80 |
| `GRAVATAR_FALLBACK` | Default image, `404`, a URL, or `none` | `mp` |
| `GRAVATAR_SECURE` | `true`/`false` (also `1`/`0`, `yes`/`no`, `on`/`off`) | `false` |
| `GRAVATAR_MAX_RATING` | `g`, `pg`, `r`, `x`, or `none` | `g` |
| `GRAVATAR_FORCE_DEFAULT` | Boolean, as `GRAVATAR_SECURE` | `false` |
| `GRAVATAR_EXTENSION` | `jpg`, `jpeg`, `png`, `gif`, `webp`, or `none` | `jpg` |
| `GRAVATAR_HASH` | `sha256` or `md5` | `sha256` |
| `GRAVATAR_BASE_URL` | An absolute `http` or `https` URL | `https://www.gravatar.com/avatar/` |
| `GRAVATAR_TIMEOUT` | A Go duration such as `2s`; `0s` turns it off | `5s` |

`none` leaves the parameter out: Laravel for Go treats an empty variable as unset. An invalid value stops
the app at startup with `ErrInvalidOption`.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-gravatar` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
44 tests · 404 PHP fixtures · 5 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-gravatar`](https://github.com/bowerbird-si/laravel-rust-gravatar) ([docs](https://oss.bowerbird.si/gravatar/)): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Contributions of every size are welcome: bug reports, failing test cases, docs fixes and features.
AI-assisted contributions are welcome too; please say what you checked. Run `scripts/kit ci` before you
open a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't sure, open an issue first.

## Credits

Based on [creativeorange/gravatar](https://github.com/brainpink/gravatar) (MIT); its licence notice is
in [NOTICE](NOTICE). Email domains are checked with
[golang.org/x/net/idna](https://pkg.go.dev/golang.org/x/net/idna).

## Status and licence

Maintenance status: active. Version 0.2.0, an alpha, under the [MIT licence](LICENSE).

Community package, not affiliated with Laravel.

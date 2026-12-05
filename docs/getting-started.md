# Getting started

This page installs the module, builds a first avatar URL and checks whether an avatar exists.

## Install

```sh
go get github.com/bowerbird-si/laravel-go-gravatar@main
```

The package is a pre-release: install it from the main branch until the first tagged version.

## Build a URL

In the examples in this guide, `g` is a `gravatar.Gravatar` and `email` holds the address.

```go
import "github.com/bowerbird-si/laravel-go-gravatar"

g, err := gravatar.New(gravatar.Size(200), gravatar.Secure(true))
if err != nil {
	return err
}

url, err := g.URL(email)
if err != nil {
	return err // gravatar.ErrInvalidEmail
}
// https://secure.gravatar.com/avatar/<hash>.jpg?s=200&d=mp&r=g
```

`<hash>` is the SHA-256 hash of the lowercased address, in hexadecimal: the URL carries the hash, not
the address. The parameters follow in PHP's order: `s` (size), `d` (fallback), `r` (rating) and
`forcedefault`. They are encoded like PHP's `http_build_query`, so a `~` in a fallback URL becomes `%7E`.

`URL` validates the address first and returns `gravatar.ErrInvalidEmail` when it is not a valid email
address. See [Email validation](email-validation.md) for the rule.

## The defaults

The zero value `gravatar.Gravatar{}` is ready to use, with the defaults of PHP's `config/gravatar.php`:

| Setting | Default |
| --- | --- |
| Size | 80 |
| Fallback | `mp` (mystery person) |
| Host | `https://www.gravatar.com/avatar/` |
| Maximum rating | `g` |
| Extension | `jpg` |
| Hash | SHA-256 |

```go
var g gravatar.Gravatar
url, err := g.URL(email)
// https://www.gravatar.com/avatar/<hash>.jpg?s=80&d=mp&r=g
```

## Reuse and override

A `Gravatar` is an immutable value, safe to share between goroutines. `With` returns a copy with more
options applied and leaves the original as it was:

```go
base, err := gravatar.New(gravatar.Secure(true))
small, err := base.With(gravatar.Size(40))
// base still gives s=80; small gives s=40
```

`Hash` returns only the hash, for when you build the URL yourself:

```go
hash, err := g.Hash(email)
// 64 hexadecimal characters, the same as in the URL
```

## Check that an avatar exists

`Exists` asks Gravatar whether the address has an avatar of its own:

```go
ok, err := g.Exists(ctx, email)
switch {
case err != nil:
	// The request failed, timed out, or Gravatar answered something other than 200 or 404.
case ok:
	// Gravatar answered 200: the address has an avatar.
default:
	// Gravatar answered 404: no avatar, or one rated above your maximum rating.
}
```

It sends one `HEAD` request. See [Checking that an avatar exists](exists.md) for timeouts, redirects and
using your own HTTP client.

## Errors

Check errors with `errors.Is`.

| Error | When |
| --- | --- |
| `gravatar.ErrInvalidEmail` | The address is not a valid email address |
| `gravatar.ErrInvalidOption` | Any invalid option, including the five below |
| `gravatar.ErrInvalidSize` | `Size` outside 0 to 2048 |
| `gravatar.ErrInvalidRating` | `MaxRating` other than `g`, `pg`, `r`, `x` or `""` |
| `gravatar.ErrInvalidExtension` | `Extension` other than `jpg`, `jpeg`, `png`, `gif`, `webp` or `""` |
| `gravatar.ErrInvalidFallback` | `Fallback` that is not a default image, `404` or an accepted URL |
| `gravatar.ErrInvalidBaseURL` | `BaseURL` that is not an absolute `http` or `https` URL |
| `gravatar.ErrUnknownGroup` | `laravelgravatar.Group` with a name that was never defined |
| `gravatar.ErrUnexpectedStatus` | `Exists` got a status other than 200 or 404 |

Error messages never contain the email address.

Next: [Options](options.md).

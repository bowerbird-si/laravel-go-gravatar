# Options

Every setting is an option passed to `gravatar.New` or `g.With`; an invalid value returns an error at once.

```go
g, err := gravatar.New(
	gravatar.Size(120),
	gravatar.MaxRating(gravatar.RatingPG),
	gravatar.Extension("png"),
)
```

Options apply in order, so when two options set the same thing, the later one wins. `With` starts from
the value's current settings and returns a copy; the original never changes.

Every invalid-option error also matches `gravatar.ErrInvalidOption`, so you can handle any bad option
alike or tell one kind from another with `errors.Is`.

## Size

```go
gravatar.Size(200) // s=200
gravatar.Size(0)   // leaves s out; Gravatar picks the size
```

The size is in pixels, from 1 to 2048 (`gravatar.MinSize` to `gravatar.MaxSize`), or 0. Anything else
is `gravatar.ErrInvalidSize`. PHP sends any integer, negative or above 2048. Default: 80.

## Fallback

```go
gravatar.Fallback(gravatar.FallbackIdenticon)               // d=identicon
gravatar.Fallback("https://example.com/images/avatar.png") // d=https%3A%2F%2Fexample.com%2Fimages%2Favatar.png
gravatar.NoFallback()                                      // leaves d out
```

The image Gravatar shows for an address with no avatar. Default: `mp`. The accepted values and the rules
for URLs are in [Fallbacks](fallbacks.md); anything else is `gravatar.ErrInvalidFallback`.

## Host

```go
gravatar.Secure(true)                                // https://secure.gravatar.com/avatar/
gravatar.Secure(false)                               // https://www.gravatar.com/avatar/
gravatar.BaseURL("https://avatars.example.com/avatar") // https://avatars.example.com/avatar/
```

`Secure` picks one of Gravatar's two hosts; both use HTTPS. Default: `https://www.gravatar.com/avatar/`,
as in PHP.

`BaseURL` sets another host, for a mirror or a test server. It takes an absolute `http` or `https` URL
and adds a trailing `/` when it is missing. User information, a query string, a fragment or an invalid
host or port is `gravatar.ErrInvalidBaseURL`. Treat it as application configuration, not user input.
PHP has no equivalent.

`Secure` and `BaseURL` set the same thing, so the last of them wins.

## Maximum rating

```go
gravatar.MaxRating(gravatar.RatingPG) // r=pg
gravatar.MaxRating("")                // leaves r out
```

Takes exactly `g`, `pg`, `r` or `x` (`gravatar.RatingG`, `RatingPG`, `RatingR`, `RatingX`). The
comparison is case-sensitive, as in PHP: `PG` is `gravatar.ErrInvalidRating`, where PHP silently leaves
it out. Default: `g`.

## Force the default image

```go
gravatar.ForceDefault(true) // forcedefault=y
```

Gravatar then always shows the fallback, even for an address that has an avatar. Default: off.
`Exists` leaves `forcedefault` out of its request, so it still works with this on.

## Extension

```go
gravatar.Extension("png") // <hash>.png
gravatar.Extension("PNG") // <hash>.png
gravatar.Extension("")    // <hash>, no extension
```

Takes `jpg`, `jpeg`, `png`, `gif` or `webp` in any case, written in lower case. A leading dot (`.png`)
and any other value are `gravatar.ErrInvalidExtension`. PHP appends whatever it is given, so `.png`
became `..png`. Default: `jpg`.

## Hash algorithm

```go
gravatar.HashAlgorithm(gravatar.SHA256) // the default
gravatar.HashAlgorithm(gravatar.MD5)
```

`SHA256` is the default and the only algorithm PHP uses. `MD5` exists for callers whose stored hashes
are MD5: the option changes only how the address is hashed here, so the same address gives the URL it
always gave under MD5. Gravatar still served an MD5-hashed avatar when this was checked on 5 December
2026, but its documentation now describes SHA-256 alone and does not promise MD5, so take `MD5` as a
legacy path with no guarantee behind it, and prefer `SHA256` for anything new.

## HTTP client and timeout

```go
gravatar.HTTPClient(myClient)      // any gravatar.Doer, such as *http.Client
gravatar.Timeout(2 * time.Second)  // per Exists call; 0 turns it off
```

These two affect only `Exists`. A nil client and a negative timeout are `gravatar.ErrInvalidOption`.
Defaults: a built-in client that doesn't follow redirects, and 5 seconds. See
[Checking that an avatar exists](exists.md).

An `HTTPClient` wrapper that delegates to `*http.Client` must drop a response whose body the
underlying client closed on error. Return `nil, err` in that case. When a custom `Doer` returns
an open body together with an error, `Exists` closes the body without reading it.

## A URL with no parameters

```go
g, err := gravatar.New(gravatar.Size(0), gravatar.NoFallback(), gravatar.MaxRating(""), gravatar.Extension(""))
url, err := g.URL(email)
// https://www.gravatar.com/avatar/<hash>
```

With every parameter left out, the URL ends at the hash. PHP writes a trailing `?` there.

Next: [Fallbacks](fallbacks.md).

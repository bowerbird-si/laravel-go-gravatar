# Fallbacks

A fallback is the image Gravatar shows for an address that has no avatar: the `d` parameter of the URL.

```go
g, err := gravatar.New(gravatar.Fallback(gravatar.FallbackRetro))
url, err := g.URL(email)
// https://www.gravatar.com/avatar/<hash>.jpg?s=80&d=retro&r=g
```

The default is `mp`, the mystery person outline, as in PHP.

## Default images

| Value | Constant |
| --- | --- |
| `mp` | `gravatar.FallbackMysteryPerson` |
| `identicon` | `gravatar.FallbackIdenticon` |
| `monsterid` | `gravatar.FallbackMonsterID` |
| `wavatar` | `gravatar.FallbackWavatar` |
| `retro` | `gravatar.FallbackRetro` |
| `robohash` | `gravatar.FallbackRobohash` |
| `blank` | `gravatar.FallbackBlank` |

`mm`, the old name of `mp`, is accepted and written as `mp`, as PHP's `fallback()` does.

## 404

```go
gravatar.Fallback(gravatar.FallbackNotFound) // d=404
```

Gravatar then answers with a 404 instead of an image, which you can handle in the browser. PHP accepts
`404` in its configuration but its `fallback()` method ignores it; Go accepts it everywhere.

## A URL of your own

```go
gravatar.Fallback("https://example.com/images/avatar.png")
// d=https%3A%2F%2Fexample.com%2Fimages%2Favatar.png
```

Gravatar downloads the image itself, so the URL has to be reachable from the public internet: a
`localhost` or intranet address won't work. The URL must:

- use `http` or `https`;
- have a host and a path (`https://example.com/` is fine, `https://example.com` is not);
- have no user information (`user:pass@`);
- contain no whitespace, control characters or backslashes;
- be ASCII only: percent-encode other characters;
- be at most 2048 bytes.

Anything else is `gravatar.ErrInvalidFallback`. PHP's URL check also accepts `javascript:`, `file:`,
`ftp:`, user information and malformed URLs.

## No fallback

```go
gravatar.NoFallback() // leaves d out
```

Gravatar then shows its own default image. `Fallback("")` is an error rather than a way to leave the
parameter out, so a missing value is found where it is made. Under Laravel for Go, set
`GRAVATAR_FALLBACK=none`.

## A closed list

`Fallback` accepts only the values above. PHP's `fallback()` silently ignores a value it doesn't
recognise, and a fallback set in PHP's configuration is sent to Gravatar unchecked.

Gravatar has added default images since this list was made, such as `initials` and `color`. PHP's
configuration passes them through; Go rejects them with `gravatar.ErrInvalidFallback`. If you need one,
host an image and use a URL fallback.

Next: [Email validation](email-validation.md).

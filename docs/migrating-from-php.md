# Migrating from PHP

This page lists each creativeorange/gravatar call and its Go equivalent, for code moving from PHP to Go.

In PHP you call the `Gravatar` facade and configure it in `config/gravatar.php`. In Go you build a
`gravatar.Gravatar` value from options, or, in a Laravel for Go app, reach the app's configured value
from the request's context.

```php
Gravatar::get($email, ['size' => 200, 'secure' => true]);
```

```go
url, err := laravelgravatar.URL(r, email, gravatar.Size(200), gravatar.Secure(true))
```

## Calls

| PHP | Go |
| --- | --- |
| `Gravatar::get($email)` | `laravelgravatar.URL(ctx, email)`, or `g.URL(email)` |
| `Gravatar::get($email, 'small')` | `g, err := laravelgravatar.Group(ctx, "small")`, then `g.URL(email)` |
| `Gravatar::get($email, ['size' => 200])` | `laravelgravatar.URL(ctx, email, gravatar.Size(200))`, or `g.With(gravatar.Size(200))` |
| `Gravatar::fallback('retro')->get($email)` | `g.With(gravatar.Fallback(gravatar.FallbackRetro))`, then `URL(email)` |
| `Gravatar::exists($email)` | `laravelgravatar.Exists(ctx, email)`, or `g.Exists(ctx, email)` |
| The `Gravatar` facade | `laravelgravatar.From(ctx)` returns the app's `gravatar.Gravatar` |
| `GravatarServiceProvider`, auto-discovered | `Packages: []laravel.Package{pkg}` in `laravel.Options`, with `pkg, err := laravelgravatar.New(…)` |
| `{{ Gravatar::get($user->email) }}` in Blade | `{{gravatar .Email}}` in a template |

Every Go call returns an error as well; check it.

## Configuration

`php artisan vendor:publish` and `config/gravatar.php` become environment variables, options in code
and `WithGroup`:

| `config/gravatar.php` key | Option | Variable |
| --- | --- | --- |
| `size` | `gravatar.Size(px)` | `GRAVATAR_SIZE` |
| `fallback` | `gravatar.Fallback(v)`, `gravatar.NoFallback()` | `GRAVATAR_FALLBACK` |
| `secure` | `gravatar.Secure(on)` | `GRAVATAR_SECURE` |
| `maximumRating` | `gravatar.MaxRating(r)` | `GRAVATAR_MAX_RATING` |
| `forceDefault` | `gravatar.ForceDefault(on)` | `GRAVATAR_FORCE_DEFAULT` |
| `forceExtension` | `gravatar.Extension(ext)` | `GRAVATAR_EXTENSION` |
| A named array such as `'small' => [...]` | `pkg.WithGroup("small", …)` | |

A `null` or empty value in PHP's configuration, which leaves the parameter out, is `Size(0)`,
`NoFallback()`, `MaxRating("")` or `Extension("")` in Go, and `0` or `none` in the variables. See
[Laravel for Go](laravel.md) for the full list and the order in which settings apply.

## Behaviour that changes

- A fallback set for one call stays on that copy only. In PHP it sticks to the singleton and leaks into
  later calls, and into `exists()`.
- `Exists` sends one `HEAD` request with a 5 second limit and no redirects. It returns an error for a
  failed request or a status other than 200 or 404, where PHP returns `false`.
- Invalid settings are errors when you set them: a size outside 0 to 2048, an unknown rating, fallback
  or extension, a fallback URL that isn't `http` or `https`. PHP drops or passes most of them silently.
- `Fallback` accepts only Gravatar's seven classic default images, `404` and URLs; `mm` becomes `mp`.
  Newer images such as `initials` are rejected. See [Fallbacks](fallbacks.md).
- `BaseURL` takes an HTTP or HTTPS destination and path prefix. Write IPv4 addresses without a
  root dot. Queries, fragments, user information and percent escapes are refused.
- A URL with every parameter left out ends at the hash, without PHP's trailing `?`.
- Email validation differs from PHP in both directions, and neither rule is a subset of the other.
  Go refuses an embedded NUL, comments, domain literals, non-letter Unicode and some whitespace that
  PHP accepts; it accepts several quoted forms and long domain labels that PHP refuses. See
  [Email validation](email-validation.md).
- `secure` and `forceDefault` turn on only for the literal `true` in PHP; in Go they are typed booleans.

The full list, with the reason for each, is in the README's
[Differences from PHP](https://github.com/bowerbird-si/laravel-go-gravatar#differences-from-php).

Next: [Cookbook](cookbook.md).

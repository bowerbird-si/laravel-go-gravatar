# Troubleshooting

Each entry is a symptom, its cause and the fix. The errors are sentinels: match them with
`errors.Is`, never by comparing messages.

## `gravatar: invalid email address`

`URL`, `Hash` and `Exists` return `ErrInvalidEmail`. The error carries no detail, so which part of the
address was refused is not in it. The common causes:

- **A domain literal**, such as `postmaster@[127.0.0.1]`. PHP accepts it and this port does not. Use a
  mailbox at a named domain.
- **Non-letter Unicode**, such as fullwidth digits `１２３` or the dot alternatives `。｡．·․`. Non-ASCII letters are
  allowed. Each domain label must also pass IDNA validation.
- **Whitespace that PHP accepts.** A no-break space or an ideographic space before or after the address
  passes in PHP and fails here. Trim with `strings.TrimSpace` first; an ASCII space or tab already
  fails in both.
- **`a""@example.com`.** An empty quoted string glued to an atom is the one such form PHP accepts, and
  this port refuses it.
- **A control character, a comment such as `(note)`, or an unquoted backslash escape.** The
  [email validation guide](email-validation.md) lists the exact cases PHP accepts.

The whole list, each case checked against PHP, is in [Email validation](email-validation.md).

## `gravatar: unknown config group`

`Group` and the `gravatar` view function return `ErrUnknownGroup` for an unknown name. The package-level
`URL` and `Exists` helpers always use the default group.

- **The name is spelled differently.** Names are case-sensitive: `thumbnail` and `Thumbnail` are two
  names.
- **The group was not registered.** Add it with `WithGroup` before `Register` runs.
- **The name contains a dot or a space.** Such a name is refused when it is added, so no group ever
  answers to it. PHP would have read `profile.thumbnail` through Laravel's dot notation as a nested
  array; here groups are a flat map, so use `profile_thumbnail`.

## `gravatar: invalid group name`

A name given to `WithGroup` is not valid.

- **It is `default`.** That name belongs to the built-in group. Choose another.
- **It is longer than 64 characters, or has characters other than ASCII letters, digits, hyphens and
  underscores.** The error says which rule; it does not repeat the name.

A name that is empty is not invalid but unknown: `Group(ctx, "")` returns `ErrUnknownGroup`, while
`Group(ctx, "default")` returns the default group.

## An option error: size, rating, extension, fallback or base URL

Each option has its own sentinel, `ErrInvalidSize`, `ErrInvalidRating`, `ErrInvalidExtension`,
`ErrInvalidFallback` and `ErrInvalidBaseURL`, and every one of them also matches `ErrInvalidOption`. No
option error quotes the value it rejected, because a value can be anything and errors end up in logs.

- **A size other than 0 or 1 to 2048**, such as `Size(-1)` or `Size(2049)`. `Size(0)` is valid: it
  leaves the `s` parameter out. Leave the option out to keep the default of 80.
- **A rating with a capital letter**, such as `MaxRating("PG")`. The four ratings are compared
  case-sensitively: `g`, `pg`, `r`, `x`.
- **An extension with a leading dot**, such as `Extension(".png")`. Give the name alone: `png`, `jpg`,
  `jpeg`, `gif` or `webp`.
- **A fallback keyword the package does not know**, such as `Fallback("initials")`. The keywords are
  the fixed set of default images Gravatar serves; see [Fallbacks](fallbacks.md).
- **A fallback URL without a path**, such as `https://example.com`. Add the path: `https://example.com/a.png`.
- **A fallback URL with non-ASCII characters.** Percent-encode it first; the URL must be ASCII.
- **A base URL with a query or a fragment.** A base URL is a host, optionally a port, and a path
  prefix. The path may be left out: `https://avatars.example.com` is accepted and used as `/`.
- **An IPv4 address written with the root dot**, such as `http://127.0.0.1./avatar`. Write the
  address without the dot. Go does not resolve that spelling as an address, and an HTTP client
  matches `NO_PROXY`, TLS and its proxy against the host as written, so the spelling is refused rather
  than rewritten.
- **A base URL with a percent-escape in its path.** Write the characters themselves.

## `Exists` returns an error where PHP returned `false`

This is a deliberate difference. PHP's `exists()` returns the same `false` for a missing avatar, a
server error, a failed request and a redirect, so an outage looks like "no avatar". This port returns
`true` for 200, `false` with no error for 404, and an error for everything else.

- **`ErrRequestCancelled`**: the caller's context was cancelled.
- **`ErrRequestTimeout`**: a deadline passed: the caller's own, the `Timeout` option's, or a timeout
  the client reported. The default probe limit is five seconds. Treat a timeout as an unknown result.
- **`ErrUnexpectedStatus`**: a status other than 200 or 404. A redirect is one of these, because the
  probe follows none.
- **`ErrRequestFailed`**: the connection failed.

To keep PHP's behaviour, treat any error as `false`. The difference is recorded in
[Migrating from PHP](migrating-from-php.md).

## `Exists` is still waiting after five seconds

The limit cancels the request, and a client supplied with `HTTPClient` that ignores its context is not
stopped by it. The response body is capped at 4 KiB read, not at time: a peer that sends nothing holds
the connection until the deadline ends the request. Use a client that honours its context, or set a
`Timeout` on the client itself.

## `httpclienttest` does not intercept `Exists`

By design. The probe does not go through the application's HTTP client, so its fakes never see it. Give
the package a client of your own with `gravatar.HTTPClient`; [Testing Exists](laravel.md#testing-exists)
has a stand-in to copy.

## The application does not start, with a message about a `GRAVATAR_` variable

A `GRAVATAR_*` value is not valid. Startup stops and the message names the variable, never its value,
because a value can be a URL with a secret in it.

- **`GRAVATAR_SIZE`**: an integer from 0 to 2048. `0` leaves the `s` parameter out.
- **`GRAVATAR_MAX_RATING`**: `g`, `pg`, `r` or `x`.
- **`GRAVATAR_EXTENSION`**: `jpg`, `jpeg`, `png`, `gif` or `webp`, with no leading dot.
- **`GRAVATAR_FALLBACK`**: a default image keyword or an http(s) URL.
- **`GRAVATAR_SECURE`, `GRAVATAR_FORCE_DEFAULT`**: `1`, `true`, `yes`, `on`, or the negative forms `0`,
  `false`, `no`, `off`, in any case.
- **`GRAVATAR_HASH`**: `sha256` or `md5`.
- **`GRAVATAR_BASE_URL`**: an http(s) URL with no query or fragment. The path may be left out, and
  an IPv4 address is written without the root dot.
- **`GRAVATAR_TIMEOUT`**: a Go duration such as `2s` or `500ms`; `0` turns the limit off.

## The URL shows a different avatar from PHP's

- **The hash differs.** PHP 1.0.26 and this port both hash with SHA-256, so a URL built from the same
  address is the same. It differs when the address is not the same: PHP's `hashEmail()` hashes any
  text it is given, while `Hash` here refuses an invalid address, and the rule for what is valid is
  not identical (see [Email validation](email-validation.md)). Use `HashAlgorithm(MD5)` or
  `GRAVATAR_HASH=md5` only for hashes you stored from an older integration that hashed with MD5; this
  package does not promise that Gravatar keeps serving them.
- **The fallback is wrong.** PHP stores the fallback on its singleton, so one call changes every later
  one. This port has no such state: apply the fallback per call with `Fallback`, or in the group.
- **The size or rating is not yours.** Check the precedence, from weakest to strongest: built-in
  defaults, then `GRAVATAR_*`, then the options given to `New`, then the group's options, then the
  options of the call. An option in code wins over the environment: `New(gravatar.Size(200))` uses 200
  whatever `GRAVATAR_SIZE` says, and an option on the call wins over all of them.

## A group is not found in a template

The `gravatar` view function takes at most one group name. An invalid address or an unknown group fails
the template with the error, so a wrong group is not silent. Resolve the name in the handler and pass it
in the view data when it comes from a request.

Next: [Migrating from PHP](migrating-from-php.md).

# One closed list of fallbacks, checked everywhere

## Context

PHP has two paths for the fallback image, and neither checks much. The fluent `Gravatar::fallback()`
maps `mm` to `mp`, accepts the seven names its source lists and any URL `filter_var` likes, and
silently ignores anything else, including `404`. The configured `fallback` key is sent as it is, so
`mm` stays `mm` and any string reaches Gravatar. The URL filter accepts every scheme, so a
configuration can hold `javascript://a/b`, `file:///etc/passwd` or `ftp://h/a.jpg`, and user
information, so a password can end up in a URL that is logged and sent to a third party.

Gravatar has added default images since that list was written, among them `initials` and `color`.

## Decision

`Fallback` accepts exactly the seven named default images (`mm` becomes `mp`), `404`, or an `http` or
`https` URL. Every fallback goes through the same check, whether it came from an option, a group or an
environment variable. Anything else, including `""`, is `ErrInvalidFallback`; `NoFallback` leaves the
`d` parameter out, which is what PHP does for an empty or falsy configured value.

A URL fallback needs a host and a path. It may not contain user information, whitespace, control
characters, a backslash or non-ASCII bytes (percent-encode them), and may be at most 2048 bytes. A
trailing root dot on the host is allowed. A host whose last label is all digits has to be a valid
IPv4 address, so `999.999.999.999` is refused.

The list is closed on purpose. A name the package does not know gets a clear error at the call site,
and a default image added later is one line in this file and a fixture case, not a silent pass-through
of whatever a configuration holds. A user who needs a newer default image passes its URL.

## Consequences

- A configured `initials` or `color` works in PHP and fails here with `ErrInvalidFallback`. The
  README says so and names the URL fallback as the way out.
- The Rust port of this package made the other choice for its fluent path: it passes any keyword of
  one to 32 lowercase ASCII letters. The shared fixtures record the two results under the ability
  `gravatar.config.fallback.unvalidated`.
- `Exists` uses `404` internally. It builds its probe with `Fallback("404")` semantics and without
  `forcedefault`, which is a recorded difference from PHP in its own right.

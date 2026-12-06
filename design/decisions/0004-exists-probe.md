# Probe for an avatar with one HEAD request

## Context

PHP's `Gravatar::exists()` calls `@get_headers()` on the URL with `fallback => 404`. That is a GET,
with no timeout, that follows redirects. It then searches the first status line for the text `200` and
returns the offset `strpos()` found, an int, or `false`. So a `5200` counts as found, a `500` is the
same `false` as a missing avatar, a failed request is `false` too, and the sticky fallback state can
turn the probe into `d=mp`, which is never a 404. The probe also keeps `forcedefault=y` when the
configuration has it on, and then Gravatar answers 404 for every address.

## Decision

`Exists(ctx, email)` makes one attempt with a `HEAD` request carrying `d=404`, the configured size,
extension and rating, and no `forcedefault`. It has no retry of its own; Go's transport can still send
the request again when a reused connection turns out to be closed. It returns `(true, nil)` for 200, `(false, nil)` for 404, and an
error for everything else: `ErrUnexpectedStatus` with the status code, or the transport error.
`false` also covers an avatar that exists but is rated above the configured maximum, which is
Gravatar's behaviour for `d=404`.

The built-in client does not follow redirects, so a 3xx is an error and a redirect target receives no
request. A `Timeout` of five seconds bounds each call unless `ctx` already has an earlier deadline.
The request goes through the `Doer` interface, which `*http.Client` satisfies, so a test supplies its
own and nothing reaches the network. The Laravel for Go adapter supplies a `Doer` that goes through the
application's `httpclient`, with redirects disabled and retries off, and maps a `StatusError` back to
its status code so a 404 stays `(false, nil)`.

## Consequences

- A caller can tell a missing avatar from an outage, which PHP cannot.
- Under Laravel for Go the probe does not use the application's HTTP client. That client carries the
  application's global headers, query parameters and hooks, and the framework offers no way to send
  through it without them: a first attempt reset the request in a hook that runs last, and the
  application's own hooks still ran first, so one could change the method and attach a body. The probe
  is isolated instead, and `HTTPClient` is the seam for a proxy or a test.
- A redirect from Gravatar is an error. Both Gravatar hosts answer 200 and 404 directly, so nothing is
  lost, and an open redirect cannot lead the probe elsewhere.
- The built-in client's error can contain the URL. It is unwrapped to the underlying cause, which for
  a timeout is `context.DeadlineExceeded`, so the digest does not end up in a log line. The adapter
  documents that Laravel's HTTP logging still records the request path.
- Nine cases in the shared fixtures (`exists.json`) cover the status lines, the network failure and
  the `forceDefault` interaction, with the status lines scripted into a `Doer`.
- One opt-in test, `TestLiveGravatarOptIn`, calls the real service and only runs with
  `GRAVATAR_LIVE_TEST=1`. Nothing else in the package's tests reaches the network.

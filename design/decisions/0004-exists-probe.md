# Probe for an avatar with one HEAD request

## Context

PHP's `Gravatar::exists()` calls `@get_headers()` on the URL with `fallback => 404`. That is a GET,
with no timeout of its own, so each read waits up to PHP's `default_socket_timeout`, 60 seconds by
default: a read timeout, not a limit on the whole call. It follows redirects. It then searches the first status line for the text `200` and
returns the offset `strpos()` found, an int, or `false`. So a `5200` counts as found, a `500` is the
same `false` as a missing avatar, a failed request is `false` too, and the sticky fallback state can
turn the probe into `d=mp`, which is never a 404. The probe also keeps `forcedefault=y` when the
configuration has it on, and then Gravatar answers 404 for every address.

## Decision

`Exists(ctx, email)` makes one attempt with a `HEAD` request carrying `d=404`, the configured size,
extension and rating, and no `forcedefault`. It has no retry of its own; Go's transport can still send
the request again when a reused connection turns out to be closed. It returns `(true, nil)` for 200,
`(false, nil)` for 404, and an error for everything else: `ErrUnexpectedStatus` with the status code,
or one of three request errors for a failed exchange. `false` also covers an avatar that exists but is
rated above the configured maximum, which is Gravatar's behaviour for `d=404`.

The package's client does not follow redirects, so a 3xx is an error and a redirect target receives no
request. A `Timeout` of five seconds bounds each call unless `ctx` already has an earlier deadline. The
limit is cooperative: it cancels the request, which stops the client at its next network operation.

**No error keeps text from the transport.** A transport's message can contain the request URL, and so
the hash of the address. `Exists` replaces it with `ErrRequestCancelled`, `ErrRequestTimeout` or
`ErrRequestFailed`, each of which keeps only the context's cause, so `errors.Is` still finds
`context.Canceled` and `context.DeadlineExceeded`. A client's own timeout error, one that reports
`Timeout()` without wrapping a context error, counts as a timeout.

The request goes through the `Doer` interface, which `*http.Client` satisfies, so a test supplies its
own and nothing reaches the network. **Under Laravel for Go the probe does not use the application's
HTTP client.** That client carries the application's global `Authorization` header, query parameters
and hooks, and the framework offers no way to send through it without them. A first attempt reset the
request in a hook registered last; the application's own hooks ran first, so one could change the
method, attach a body, or rewrite the status through an `AfterResponse` hook. The probe is sent by the
package's own client instead, and `HTTPClient` is the seam for a proxy or a test.

## Consequences

- A caller can tell a missing avatar from an outage, which PHP cannot.
- The hash of an address is not in any error a caller can log.
- `httpclienttest` fakes do not intercept the probe, because they live on the application's client. A
  test of code that calls `Exists` supplies its own client with `HTTPClient`; `docs/laravel.md` shows
  the shape.
- A supplied client sets its own redirect and retry policy, and it receives the full request URL, so a
  client that logs its requests records the hash. The option's documentation says so.
- The package's client leaves `Transport` unset, so it uses Go's process-wide default transport, with
  Go's standard proxy settings taken from the environment. The package does not own a transport.
- The time limit cannot preempt a supplied client that ignores its context, and `Timeout(0)` removes
  it. The response body is read through a 4 KiB limit and closed: a cap on bytes, not on time.
- A redirect from Gravatar is an error. Both Gravatar hosts answer 200 and 404 directly, so nothing is
  lost, and an open redirect cannot lead the probe elsewhere.
- Nine cases in the shared fixtures (`exists.json`) cover the status lines, the network failure and
  the `forceDefault` interaction, with the status lines scripted into a `Doer`.
- One opt-in test, `TestLiveGravatarOptIn`, calls the real service and only runs with
  `GRAVATAR_LIVE_TEST=1`. Nothing else in the package's tests reaches the network.

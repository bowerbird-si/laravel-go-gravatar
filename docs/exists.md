# Checking that an avatar exists

`Exists` asks Gravatar whether an email address has an avatar of its own, with one HTTP `HEAD` request.

```go
ok, err := g.Exists(ctx, email)
```

| Gravatar answers | Result |
| --- | --- |
| 200 | `true, nil` |
| 404 | `false, nil` |
| Any other status | `false`, an error matching `gravatar.ErrUnexpectedStatus` |
| No answer | `false`, an error matching `gravatar.ErrRequestFailed` |
| Cancelled, or the time limit passed | `false`, an error matching `gravatar.ErrRequestCancelled` or `gravatar.ErrRequestTimeout` |

An invalid address returns `gravatar.ErrInvalidEmail` without a request, and a nil `ctx` returns
`gravatar.ErrInvalidOption`.

The three request errors keep nothing from the transport. Its message can contain the request URL, and
so the hash of the address, so `Exists` returns the category alone. `ErrRequestCancelled` also matches
`context.Canceled` and `ErrRequestTimeout` also matches `context.DeadlineExceeded`, so a caller can still
tell a timeout from a failure.

## The request

`Exists` builds the same URL as `URL`, with two changes: `d=404`, so a missing avatar answers 404 instead
of a default image, and no `forcedefault`, so the answer reflects the address and not the setting. Size,
rating, extension, hash and host stay as configured:

```text
HEAD https://www.gravatar.com/avatar/<hash>.jpg?s=80&d=404&r=g
User-Agent: laravel-go-gravatar
```

A client supplied with `HTTPClient` receives this full URL, including the address hash. Its own
logging and redirect policy determine where the URL goes.

The maximum rating stays in the request, so Gravatar also answers 404 for an avatar that exists but is
rated above it. To ask about every avatar, check with a copy that allows every rating:
`g.With(gravatar.MaxRating(gravatar.RatingX))`.

## Time limit

Each call has a 5 second limit by default. Change it with `Timeout`, or turn it off with `Timeout(0)`:

```go
g, err := gravatar.New(gravatar.Timeout(2 * time.Second))
```

When `ctx` already has an earlier deadline, that deadline applies. When the limit passes, the error
matches `context.DeadlineExceeded`.

## Redirects

The built-in client doesn't follow redirects: a 3xx answer is `gravatar.ErrUnexpectedStatus`. A client
you supply with `HTTPClient` follows its own redirect policy.

## Your own HTTP client

```go
g, err := gravatar.New(gravatar.HTTPClient(&http.Client{Transport: myTransport}))
```

`HTTPClient` takes any `gravatar.Doer`, an interface with `*http.Client`'s `Do` method. It must be safe
for concurrent use. Use it for a proxy, tracing, or a test double. With `BaseURL` you can also point the
request at an `httptest.Server`.

`Exists` makes one attempt: it does not follow redirects and has no retry of its own. With the
package's own client one call puts one request on the wire, because it keeps no connection alive: each
connection is closed as soon as its response is read. A client you supply with `HTTPClient` sets its
own redirect and retry policy, and may reuse connections or send the request again.

A redirect is not followed, and a 3xx answer is `ErrUnexpectedStatus`. One case is different: a
redirect whose `Location` cannot be parsed is `ErrRequestFailed`, because Go's client closes the
connection and returns no response for it. The probe followed nothing either way.

The time limit is cooperative. `Exists` cancels its request when the deadline passes, which stops the
built-in client at the next block on the network. It cannot preempt a hook or a client you supplied
that ignores its context. `Timeout(0)` removes the limit.

Under Laravel for Go, `laravelgravatar` sends the probe with the package's own client. It does not use
the application's HTTP client, so the application's global headers, query parameters and hooks never
reach Gravatar. To test it, supply a client; see [Laravel for Go](laravel.md#testing-exists).

## How PHP differs

PHP's `exists()` uses `@get_headers()`: a `GET` that follows redirects, sets no timeout of its own,
and reads with PHP's `default_socket_timeout`, a read timeout of 60 seconds by default. It is not a
limit on the whole call: each read gets it again, and a slow server can hold `exists()` for longer. It searches the first status line for the text `200`,
so a `5200` counts as found, and it returns the same `false` for a 404, a 500 and a network failure. It also keeps `forcedefault=y` in the request, so with
`forceDefault` on, every address answers 404. And after any earlier `get()` on the same instance, PHP
sends `d=mp` instead of `d=404` and never reports a missing avatar. Go has none of these behaviours.

Next: [Laravel for Go](laravel.md).

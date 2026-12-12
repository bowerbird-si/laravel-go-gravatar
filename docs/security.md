# Security

The package hashes an email address and puts the hash in an image URL, and `Exists` sends one request
to a host that configuration can change. This page says what the package protects, what it checks, and
what is left to the application. The full model, with the test behind each control, is in the
repository as [`design/threat-model.md`](https://github.com/bowerbird-si/laravel-go-gravatar/blob/main/design/threat-model.md).

## What is worth protecting

- **The email address.** It identifies a person. The package sends Gravatar a hash of it, never the
  address, and puts it nowhere else.
- **The hash.** It is a stable identifier of the same person: anyone with a candidate address can hash
  it and compare. It belongs in the image URL, which is its purpose, and in no error message or log line
  the application did not choose to write.
- **Your application's HTTP credentials.** A global `Authorization` header, query parameters and hooks
  are for your own APIs and for no one else.
- **Your network.** A request to a configured host must not become a way to reach an address you did
  not intend.
- **The existence result.** It can reveal whether an address has a publicly visible avatar.
- **Service availability.** A slow or malformed response can delay requests that wait for an avatar check.

## What the package checks

| Input | Treated as | What happens to a bad value |
| --- | --- | --- |
| The email passed to `URL`, `Hash` and `Exists` | Untrusted: anyone who can submit a form | `ErrInvalidEmail`; nothing is sent or built |
| A group name given to `WithGroup`, `Group` or the `gravatar` view function | Untrusted: a template can pass anything a request holds | `ErrInvalidGroupName` or `ErrUnknownGroup`; the name is not repeated |
| Size, fallback, rating, extension, base URL, hash algorithm, client, timeout | Your configuration | The option's error; the value is not quoted |
| `GRAVATAR_*` environment variables | Your deployment | Startup fails, naming the variable and not its value |
| Response status, headers and bytes | Untrusted network peer | The status determines the result. The built-in client declines redirects and closes the response. |
| Environment proxy | Trusted deployment setting | `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` control the built-in client's route. |

## What the package guarantees

**No error carries the address, its hash, or a string you passed.** `ErrInvalidEmail` has no detail.
`Exists` replaces the transport's error, which can contain the request URL and so the hash, with one
of three errors that keep only the category: `ErrRequestCancelled`, `ErrRequestTimeout` or
`ErrRequestFailed`. No option error quotes a string it rejected, because any string can be passed as a
rating, an extension or a group name, including a hash, and errors end up in logs. Two option errors do
quote a number, which cannot carry a secret: the size, and the HTTP status of an unexpected answer.

```go
_, err := g.Exists(ctx, email)
switch {
case errors.Is(err, gravatar.ErrRequestTimeout):
	// Gravatar did not answer in time. The error says so and nothing else.
case errors.Is(err, gravatar.ErrUnexpectedStatus):
	// A status other than 200 or 404, a redirect included.
}
```

**Nothing from the URL can be injected.** Every piece of the URL is generated or checked against a
closed list. The hash is hexadecimal, the size an integer from 1 to 2048 or absent, the rating one of
four values and the extension one of five. A fallback URL must have an http or https scheme, a host and
a path, and may hold no user information, whitespace, control character, backslash or non-ASCII byte,
so nothing in it can end the value and start another parameter.

**A base URL is a destination and a path prefix, nothing more.** It may hold no user information,
query, fragment or percent-escape, and its host must be a valid name, IP address or bracketed literal.
So the hash is always a path segment of its own, and the host cannot be spelled in a form that
different readers take differently, such as a hexadecimal or octal number. The path itself is yours:
it is sent to that host as written, reserved characters percent-encoded, and it appears in every image
URL. Do not put a secret in it.

**The existence probe is isolated from your application's HTTP client.** Under Laravel for Go the probe
does not go through it, so a global `Authorization` header, query parameters, a base URL and hooks never
reach Gravatar. A loopback server sees exactly one `HEAD` with the package's own query, with all of those
configured. See [Testing Exists](laravel.md#testing-exists) for how to test code that calls `Exists`.

**The probe changes nothing and does not multiply.** It sends `HEAD` with `d=404`, and calls the client
once with no retry loop of its own. With the package's own client one call is one request: it keeps no
connection alive, so a peer has no connection left open on which to send more. A redirect is not
followed: a 3xx answer is `ErrUnexpectedStatus` and the redirect target gets no request, and a 101
Switching Protocols answer is closed without being read. Each call has a 5 second limit by default,
never later than your own deadline. A `false` also covers an avatar that exists but is rated above the
configured maximum, which is how Gravatar answers `d=404`.

**The probe's transport belongs to the package.** It is built from Go's standard defaults and never
reads the process-wide transport, which any other package can replace. Over plain HTTP the proxy set
with `HTTP_PROXY` sees the request URL, and with it the hash, as it would for any client.

These three hold for the package's own client. A client supplied with `HTTPClient` sets its own
redirect and retry policy, and the limit cannot stop a client that ignores its context.

**Values are immutable.** A `Gravatar` cannot change after it is built and is safe to use from many
goroutines at once, so one request cannot alter what another sends.

## What is logged

The package writes no log lines and has no telemetry. Tests exercise rejected redirects,
transport errors and a peer sending extra response bytes. A plain HTTP proxy sees the full
probe URL. A supplied client can log the URL or follow redirects according to its own policy.

- An error from `Exists` logged by your application holds the category only, never the hash or the
  address.
- Laravel's HTTP client logs and traces the path of each request sent through it. The probe is not sent
  through it, so the hash reaches those lines only through a request your application makes itself.

## What is left to the application

- **`BaseURL` chooses where the request goes.** It exists for a mirror or a test server, and it may
  point at an internal address. Set it in code or in the environment, never from a request.
- **A client supplied with `HTTPClient` sets its own policy.** It can follow redirects or retry, and it
  sees the request URL, which contains the hash. A client that logs its requests records that hash. The
  three request errors still keep the hash out of what `Exists` returns.
- **A path can hold a secret.** The path of a base URL or of a fallback URL is configuration and is
  checked for shape, not for content. A query string that holds a secret is sent to Gravatar, and for a
  fallback it also becomes part of a public image URL. The package cannot know which bytes are secret.
- **The hash identifies a person.** That is Gravatar's model and this port keeps it. Use Gravatar only
  where the people concerned have agreed to it, and remember that `Exists` tells a caller whether an
  address is registered, which some people consider private.

To report a vulnerability, see [`SECURITY.md`](https://github.com/bowerbird-si/laravel-go-gravatar/blob/main/SECURITY.md).

Next: [Troubleshooting](troubleshooting.md).

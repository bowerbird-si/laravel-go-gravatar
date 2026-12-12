# Gravatar threat model

The package builds a URL from an email address and configuration values, and `Exists` sends one HTTP
request to a host that configuration can change. `kit.toml` sets `security_sensitive = true`. This file
records what the package trusts, what it defends against, and the test that shows each control. The
design is shared with the Rust port of the same PHP package; this file is about the Go code.

## Assets

- **The email address.** It identifies a person. The package sends Gravatar a hash of it, never the
  address, and must not put the address anywhere else either.
- **The hash of the address.** It is a stable identifier of the same person: anyone who has a candidate
  address can hash it and compare. It is public by design in a Gravatar URL, so it belongs in the image
  URL and nowhere a user did not ask for it, such as an error message or a log line the application
  did not choose to write.
- **The application's HTTP credentials.** An application often configures a global `Authorization`
  header, query parameters or signing hooks for its own API calls. They are for those APIs and for no
  one else.
- **The application's network.** A request to a host of the configuration's choosing must not become a
  way to reach an address the application did not intend.
- **Avatar-existence information.** The result can disclose whether an address has a visible avatar.
- **Service availability.** A caller waiting on an avatar probe shares its latency and failures.

## Trust boundaries

| Input | Who controls it | Treated as |
| --- | --- | --- |
| The email address passed to `URL`, `Hash` and `Exists` | Anyone who can submit a form or query parameter | Untrusted |
| `WithGroup`'s name and the name passed to `Group` and to the `gravatar` view function | The application, and through a template anything a request holds | Untrusted |
| Options: size, fallback, rating, extension, base URL, hash algorithm, client, timeout | The application's code | Trusted configuration |
| `GRAVATAR_*` environment variables | The deployment | Trusted configuration |
| `BaseURL` | The application's code | Trusted, and it chooses the destination |
| `HTTPClient` | The application's code | Trusted, and it sets the request policy |
| Gravatar's response status, headers and bytes | Gravatar, a proxy or another network peer | Untrusted |
| Environment proxy configuration | The deployment | Trusted routing and a destination that can see plaintext HTTP probes |

Untrusted means malformed or hostile input must be refused without side effects. Trusted configuration
is the operator's responsibility: the package validates its shape, and documents what a wrong value
does, but does not defend against an operator who configures a hostile one.

## Controls

- **The address never leaves the process.** The only bytes of it that are sent, or written into a URL,
  are its hash. `Hash` returns the hash to the caller by design; what no path does is put the address
  itself into a request, an error or a log line. No error contains the address: `ErrInvalidEmail` has
  no detail, and every other error is built from the option's kind, not its value where the value can
  be an address (`gravatar_test.go::TestInvalidEmailError`).
- **No caller-supplied string in a returned error.** The email address and its hash occur in the
  avatar URL, which `Hash` also returns on request. `ErrInvalidEmail` has no detail. `Exists` replaces
  a transport's error, whose message can contain the request URL and so the hash, with one of three
  request errors that keep only the context's cause. No option error quotes the string it rejected,
  because any string can be passed as a rating, an extension, a port or a group name, including a
  hash, and an error ends up in a log. Two option errors quote a number, which cannot carry a secret:
  the size, and the HTTP status of an unexpected answer.
  (`gravatar_test.go::TestInvalidEmailError`, `options_test.go::TestErrorsCarryNoCallerString`,
  `options_test.go::TestRequestErrorCategories`,
  `laravelgravatar/laravelgravatar_test.go::TestRequestErrorsCarryNoDigest`).
- **No application credentials reach Gravatar.** Under Laravel for Go the probe does not use the
  application's HTTP client. That client carries the application's global `Authorization` header, query
  parameters, a base URL and hooks, and the framework offers no way to send through it without them. A
  first fix reset the request in a hook registered last; a review showed that the application's own
  hooks run before it, so one could change the method, attach a body, or rewrite the status through an
  `AfterResponse` hook. The probe is now sent by the package's own client, and a loopback server sees
  one `HEAD` with the package's query and nothing else, with all of those settings configured
  (`laravelgravatar/laravelgravatar_test.go::TestProbeCarriesNothingFromTheApplication`). The test seam
  is `gravatar.HTTPClient`; see "Known gaps" for what a supplied client can still do.
- **Nothing from a request is echoed in an error.** A group name can come from a template. No error
  repeats it, so a crafted name cannot put attacker-chosen text, such as a hash, into a log
  (`laravelgravatar/laravelgravatar_test.go::TestGroupNamesAreNotEchoed`). An invalid `GRAVATAR_*`
  value is reported by variable name only
  (`laravelgravatar/laravelgravatar_test.go::TestInvalidEnvFailsStartupWithoutLeakingValues`).
- **No injection into the URL.** Every piece of the URL is either generated or checked against a closed
  list. The hash is hexadecimal. The size is an integer in 1 to 2048 or absent. The rating is one of
  four values, compared case-sensitively. The extension is one of five names, written in lower case,
  with no leading dot. A fallback URL has an http or https scheme, a host, a path, no user information,
  no whitespace, control character or backslash, and ASCII bytes only, so a space cannot end the value
  and start a parameter. A query string is encoded with PHP's escaping
  (`gravatar_test.go::TestInvalidOptions`, `gravatar_test.go::TestFallbackOptionsAndRFC1738Encoding`).
- **A base URL is a destination and a path prefix, nothing more.** It may not contain user information,
  a query, a fragment or an opaque form; its scheme is http or https; and its path is a plain ASCII
  prefix with no percent-escape, so the hash is always a path segment of its own. The path is
  configuration and goes to that host as written, with reserved characters percent-encoded by the URL
  standard; it can hold whatever the application puts in it, so it must not be built from a request
  and must not hold a secret (`options_test.go::TestOptionErrorSentinels`, `FuzzBaseURL`).
- **A redirect is not followed.** The package's client disables redirects, so a 3xx answer is
  `ErrUnexpectedStatus` and the redirect target gets no request
  (`gravatar_test.go::TestExistsResponsesAndSequences`,
  `laravelgravatar/laravelgravatar_test.go::TestExistsRedirectDisabledAndDeadline`). This covers the
  existence probe only: Gravatar fetches a URL fallback itself, outside the package's control. A client
  supplied with `HTTPClient` keeps its own policy; the option's documentation says so.
- **The probe changes nothing and does not multiply.** `Exists` sends `HEAD`, with `d=404` and no
  `forcedefault`. It calls the client once and has no retry loop of its own, so a failing host cannot
  multiply requests (`gravatar_test.go::TestExistsResponsesAndSequences`). With the built-in client
  one call is one request: its connections are not kept alive, so there is no reused connection for
  Go's transport to resend on. A client supplied with `HTTPClient` may do either.
- **A probe is bounded in time, cooperatively.** Five seconds by default, or `Timeout`, and never later
  than the caller's own deadline (`gravatar_test.go::TestExistsTimeoutAndDeadline`). The limit works by
  cancelling the request, which stops the built-in client at its next network operation. It cannot
  preempt a client supplied with `HTTPClient` that ignores its context, and `Timeout(0)` removes it.
  The response body is read through a 4 KiB cap and closed on every path, including an error
  (`gravatar_test.go::TestExistsClosesBodyOnError`). That is a cap on bytes read, not on time: a peer
  that sends nothing holds the connection until the deadline ends the request.
- **The status is read before the body.** A 101 Switching Protocols answer makes Go hand the switched
  connection over as the body, and reading it is no longer bounded by the request's context: a peer
  that answered 101 and stayed silent held `Exists` past its deadline. `Exists` reads the status
  first, and closes a protocol switch without reading it
  (`gravatar_test.go::TestExistsProtocolSwitchReturns`).
- **The built-in client owns its transport, and keeps no connection alive.** The transport is written
  out from the standard defaults and never reads `http.DefaultTransport`, which any other package can
  replace in an `init` function: a replacement receives no probe, never sees the request URL, which
  contains the hash, and cannot make this package fail to import
  (`gravatar_test.go::TestProbeIgnoresDefaultTransport`). Connections are not kept alive after a
  response. A kept-alive connection has a reader waiting for the peer's next bytes, and Go logs what a
  peer sends after a response ("Unsolicited response received on idle HTTP channel" quotes the
  bytes), so a mirror could put the digest into the process log while `Exists` succeeded. With
  keep-alives off the connection is closed as soon as its response is read
  (`gravatar_test.go::TestProbeLogsNothingFromThePeer`). This holds for HTTP/2 as well, which the
  transport negotiates over TLS: each probe uses a connection of its own
  (`gravatar_test.go::TestProbeOneConnectionPerCallHTTP2`). The proxy comes from `HTTP_PROXY`,
  `HTTPS_PROXY` and `NO_PROXY`, as with any Go client: over plain HTTP a proxy sees the request URL,
  and with it the hash.
- **A base URL may not write an IPv4 address with the root dot.** Go does not resolve `127.0.0.1.` as
  an address, and every part of an HTTP client treats the written host as a string: `NO_PROXY` is
  matched against it, so Go's own bypass for `127.0.0.1` did not apply and the probe, whose URL
  carries the hash, was sent to the proxy; TLS takes its name from it; and a proxy is chosen by it.
  Rewriting the address broke a `NO_PROXY` rule written for the dotted form, and leaving it broke the
  rules written for the plain one, in a supplied client as much as in the built-in one. So `BaseURL`
  refuses the spelling, and the address is written without the dot
  (`gravatar_test.go::TestBaseURLRefusesDottedIPv4`). No address that reaches a request is dotted,
  so the built-in transport needs no hook for the proxy, for TLS or for dialing
  (`gravatar_test.go::TestBaseURLHostIsNeverDotted`). A name keeps its root dot, and a fallback URL
  keeps its dot, because Gravatar fetches that.
- **An error decides when a response comes with one.** `http.Client` returns no response with an
  error, and for a redirect whose `Location` cannot be parsed the result is `ErrRequestFailed`: the
  probe did not succeed, and it followed nothing
  (`gravatar_test.go::TestExistsRedirectWithUnusableLocation`). A supplied `Doer` may return a
  response together with an error. Its body is closed unread and the error decides: a 200 beside
  `context.DeadlineExceeded` is `ErrRequestTimeout`, not a success
  (`gravatar_test.go::TestExistsClosesBodyOnError`). An `*http.Client` is the exception: it closes
  the body itself before returning it with an error, as when its `CheckRedirect` rejects a redirect,
  so `Exists` leaves that body alone and never closes it a second time
  (`gravatar_test.go::TestExistsLeavesClientBodyToClient`).
- **Malformed input is refused.** The email rule is a parser of untrusted input and has a fuzz target
  with a committed corpus (`FuzzValidEmail`). The fallback URL and base URL checks are parsers of
  configuration and are fuzzed the same way (`FuzzFallbackURL`, `FuzzBaseURL`), and so is the group
  name rule (`FuzzValidGroupName`). A clean run is evidence that no input panics or breaks the
  invariant each target asserts; it is not a proof that the validation is complete.
- **The values are immutable.** A `Gravatar` value cannot change after it is built and is safe to use
  from many goroutines at once, so one request cannot alter what another sends
  (`gravatar_test.go::TestConcurrencySafety`, `gravatar_test.go::TestOptionsAndWithImmutability`).

## What is logged

The package writes no log lines and has no telemetry. What can reach the *application's* logs:

- An application that logs the error from `Exists` gets the category and, for a timeout or
  cancellation, the context's cause. It never gets the hash or the address. The same holds for every
  option error: none quotes the value it rejected.
- A client supplied with `HTTPClient` sees the request URL, which contains the hash. What it records is
  the application's choice; the package's own client records nothing.
- Laravel's HTTP client logs and traces the path of each request sent through it. The probe is not, so
  the hash reaches those lines only through a request the application makes itself.

## Known gaps

- **`BaseURL` chooses the destination and may point at an internal address.** This is by design: the
  option exists for a mirror or a test server. The package treats it as trusted configuration and
  documents that it must be set by the application, never from a request.
- **A supplied `HTTPClient` sets its own policy and sees the request.** It can follow redirects or
  retry, so the one-attempt and no-redirect controls do not hold for it. It receives the full request
  URL, which contains the hash, so a client that logs its requests records that hash. The three
  request errors still keep the hash out of what `Exists` returns. The option's documentation says so.
- **A path can hold configuration data.** The path of a base URL or of a fallback URL is configuration
  and is not inspected beyond the rule that it may hold no escape, no userinfo and no forbidden
  character. A path or query that holds a secret, if an application puts one there, is sent to
  Gravatar; for a fallback it also becomes part of a public image URL. The validators cannot know
  which bytes are secret.
- **The hash is a stable identifier.** It is public by design: anyone with a candidate address can
  hash it and compare. That is Gravatar's model, and the package does not try to change it. It only
  keeps the hash out of places a user did not ask for.
- **Framework logging under Laravel for Go.** The package writes no log lines. Laravel's HTTP client
  logs and traces each request's path, which contains the hash, for any request that goes through it.
  The probe no longer does, so the hash reaches those logs only if the application sends it there
  itself.

## Release evidence

- `kit ci` passes on the release candidate, including `govulncheck`.
- An independent `review-port` audit and a security review of the release candidate, each by a session
  that did not write the package, are recorded in the release pull request.
- The fuzz targets run with their committed corpora in `kit ci`. Their seeds are the fixture cases that
  showed a real defect: a quoted string glued to an atom, a scheme-less fallback, a base URL with a
  query string.

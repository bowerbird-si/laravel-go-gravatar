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

## Trust boundaries

| Input | Who controls it | Treated as |
| --- | --- | --- |
| The email address passed to `URL`, `Hash` and `Exists` | Anyone who can submit a form or query parameter | Untrusted |
| `WithGroup`'s name and the name passed to `Group` and to the `gravatar` view function | The application, and through a template anything a request holds | Untrusted |
| Options: size, fallback, rating, extension, base URL, hash algorithm, client, timeout | The application's code | Trusted configuration |
| `GRAVATAR_*` environment variables | The deployment | Trusted configuration |
| `BaseURL` | The application's code | Trusted, and it chooses the destination |
| `HTTPClient` | The application's code | Trusted, and it sets the request policy |
| Gravatar's response status | A third party on the network | Untrusted |

Untrusted means malformed or hostile input must be refused without side effects. Trusted configuration
is the operator's responsibility: the package validates its shape, and documents what a wrong value
does, but does not defend against an operator who configures a hostile one.

## Controls

- **The address never leaves the process.** `URL`, `Hash` and `Exists` send and return only the hash.
  No error contains the address: `ErrInvalidEmail` has no detail, and every other error is built from
  the option's kind, not its value where the value can be an address
  (`gravatar_test.go::TestInvalidEmailError`).
- **No hash in a returned error.** A transport's error message can contain the request URL and so the
  hash. `Exists` replaces it with one of three request errors that keep only the context's cause.
  This holds for the built-in client, for a client the application supplies, and through the Laravel
  adapter (`gravatar_test.go::TestExistsTimeoutAndDeadline`,
  `laravelgravatar/laravelgravatar_test.go::TestRequestErrorsCarryNoDigest`).
- **No application credentials reach Gravatar.** The Laravel adapter sends through the application's
  HTTP client, which carries its global headers, query parameters and hooks. A hook that runs last
  resets the request to the probe this package built, so the destination, the query and the headers are
  exactly those of the probe (`laravelgravatar/laravelgravatar_test.go::TestProbeCarriesNothingFromTheApplication`).
  One limit: an application hook still runs before that, and can observe the request it was called
  with. It can no longer change what is sent. The framework has no option to skip inherited settings;
  see "Known gaps".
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
- **The base URL cannot carry data or a fragment.** It may not contain user information, a query, a
  fragment or an opaque form, and its scheme is http or https (`options_test.go::TestOptionErrorSentinels`).
- **A redirect is not followed.** The built-in client and the Laravel adapter disable redirects, so a
  3xx answer is `ErrUnexpectedStatus` and the redirect target gets no request
  (`gravatar_test.go::TestExistsResponsesAndSequences`,
  `laravelgravatar/laravelgravatar_test.go::TestExistsRedirectDisabledAndDeadline`). A client supplied
  with `HTTPClient` keeps its own policy; the option's documentation says so.
- **The probe changes nothing.** `Exists` sends `HEAD`, with `d=404` and no `forcedefault`. It makes one
  attempt and does not retry on its own, so a failing host cannot multiply requests
  (`gravatar_test.go::TestExistsResponsesAndSequences`).
- **A probe is bounded in time.** Five seconds by default, or `Timeout`, and never later than the
  caller's own deadline (`gravatar_test.go::TestExistsTimeoutAndDeadline`). The response body is drained
  through a 4 KiB limit and closed, so a hostile peer cannot hold a connection open with a body.
- **Malformed input is refused.** The email rule is a parser of untrusted input and has a fuzz target
  with a committed corpus (`FuzzValidEmail`). The fallback URL and base URL checks are parsers of
  configuration and are fuzzed the same way (`FuzzFallbackURL`, `FuzzBaseURL`), so a malformed value
  cannot panic or be accepted partly. Group names are checked byte by byte (`FuzzValidGroupName`).
- **The values are immutable.** A `Gravatar` value cannot change after it is built and is safe to use
  from many goroutines at once, so one request cannot alter what another sends
  (`gravatar_test.go::TestConcurrencySafety`, `gravatar_test.go::TestOptionsAndWithImmutability`).

## What is logged

The package writes no log lines and has no telemetry. Two things reach the *application's* logs through
the framework, and the documentation says so:

- Laravel's HTTP client logs and traces each request's path, which contains the hash.
- An application that logs the error from `Exists` gets the category and, for a timeout or
  cancellation, the context's cause. It never gets the hash or the address.

## Known gaps

- **`BaseURL` chooses the destination and may point at an internal address.** This is by design: the
  option exists for a mirror or a test server. The package treats it as trusted configuration and
  documents that it must be set by the application, never from a request.
- **An application's `BeforeSending` hook runs for the probe.** The adapter strips what it adds, but a
  hook with a side effect of its own still runs. The framework offers no way to send through the
  application's transport without its hooks.
- **A supplied `HTTPClient` sets its own policy.** It can follow redirects or retry. The option's
  documentation says so, and the three request errors still keep the hash out of what it returns.

## Release evidence

- `kit ci` passes on the release candidate, including `govulncheck`.
- An independent `review-port` audit and a security review of the release candidate, each by a session
  that did not write the package, are recorded in the release pull request.
- The fuzz targets run with their committed corpora in `kit ci`. Their seeds are the fixture cases that
  showed a real defect: a quoted string glued to an atom, a scheme-less fallback, a base URL with a
  query string.

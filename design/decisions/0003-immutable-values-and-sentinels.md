# Immutable values, and one sentinel per invalid option

## Context

PHP's `Gravatar` is a singleton. `fallback()` and `defaultParameter()` write the fallback onto it, so
one call changes the next: `fallback('retro')->get()` leaks `d=retro` into later calls, and after one
`get()` a later `exists()` probes with `d=mp` instead of `d=404` and never reports a missing avatar.
Go has no reason to carry that state, and a value shared between goroutines must not be mutable.

Every option can fail. One sentinel for all of them would tell a caller that something is wrong with
their configuration but not what.

## Decision

`Gravatar` is an immutable value with no exported fields. `New` and `With` return a copy, and `With`
on a value that already has explicit settings keeps them: `Size(0)`, `NoFallback()` and `Timeout(0)`
survive a later `With`. The zero value is PHP's shipped configuration. A `[0]func()` field makes the
type incomparable, so a field can be added later without breaking `==` for anyone.

Each invalid option has its own sentinel: `ErrInvalidSize`, `ErrInvalidRating`,
`ErrInvalidExtension`, `ErrInvalidFallback` and `ErrInvalidBaseURL`. Each also matches
`ErrInvalidOption`, through an `Is` method, so `errors.Is(err, gravatar.ErrInvalidOption)` still
catches every bad option and existing code keeps working when a sentinel is added.
`ErrUnknownGroup` and `ErrInvalidEmail` are not option errors: one is a lookup, the other is input.
No error message contains the email address.

`Option` is an opaque struct, not a `func(*Gravatar) error`, so a caller cannot keep a pointer to the
value being configured.

## Consequences

- The sticky-fallback sequences in the shared fixtures (`sequences.json`) pass by construction: every
  call starts from the configuration, never from an earlier call.
- A caller can log or branch on the kind of a bad option without matching message text.
- Adding a sentinel later is an addition, which the versioning rules treat as compatible.
- The maximum rating is compared case-sensitively, as PHP's `in_array` does, and the extension is an
  allow-list written in lower case, so a value can never add a path segment or a query string.

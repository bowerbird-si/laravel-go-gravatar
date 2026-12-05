# Validate the address as a deliverable one, not as PHP's parser does

## Context

PHP's `Gravatar::checkEmail()` runs Laravel's `required|email` rule, which asks only whether
`egulias/email-validator`'s parser finds no error. Run against Laravel 13.45 and the validator 4.0.5,
that rule accepts input no mail system delivers: NUL bytes, RFC comments, whitespace and Unicode
separators, backslash escapes, domain literals, and any non-ASCII token that is not a symbol,
separator or control character, so fullwidth digits, the dot alternatives `。｡．·․`, combining marks
and circled digits all pass. It has no length rule for the local part. It also rejects a valid
63-byte domain label when another one follows it ([egulias/EmailValidator#417]).

A port has to choose between reproducing those verdicts and refusing them. Hashing `"a\x00@b.c"`
produces a URL for an address nobody typed.

[egulias/EmailValidator#417]: https://github.com/egulias/EmailValidator/issues/417

## Decision

`validEmail` agrees with PHP on every address that can receive mail, is stricter where PHP's verdict
is an accident of its lexer, and fixes #417. Concretely, Go rejects NUL and other control characters,
comments, whitespace, backslash escapes, domain literals, and any rune that is not an ASCII letter,
digit, hyphen, dot or one of the atext specials, or a non-ASCII letter. It accepts an empty quoted
local part and a quoted string ending in an escaped backslash, both allowed by RFC 5322 and rejected
by PHP's lexer. Lengths follow PHP: 254 bytes for the address, no rule for the local part, a domain of
at most 253 bytes and labels of at most 63 bytes measured on the punycode form.

The address is validated before any trimming or lowercasing, as PHP does. The hash then uses PHP's
six trim characters and lowercases ASCII only.

The domain goes through `golang.org/x/net/idna` with the lookup profile to measure its labels on the
punycode form. Because that profile silently maps some characters to others (it drops format
characters and turns `。` into `.`), the runes are limited first, and a domain with non-ASCII letters
is decoded back and has to equal the input ignoring case. Nothing may change on the way to the hash.

Every difference from PHP is recorded in the shared fixtures' `differences.json` under the ability
`gravatar.email.validate`, 54 cases, and `TestEmailValidation` pins the rule.

## Consequences

- A user whose PHP application accepted one of these addresses gets `ErrInvalidEmail` after the port.
  The error never contains the address.
- The two ports of this package differ here: the Rust port follows its framework's `email` rule and
  accepts emoji and format characters. Each `parity.toml` states its own reason.
- The Rust port of this package owns the fixtures, so a new edge case goes there first and is synced.
- The one dependency of the root package is `golang.org/x/net`, for IDNA. The framework already
  depends on it, so it adds nothing to an application's graph.

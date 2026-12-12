# Validate the address as an ordinary one, not as PHP's parser does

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

`validEmail` enforces a deliberate subset of what the mail standards allow, and differs from PHP in
both directions; neither rule is a subset of the other. It is narrower than SMTP in two ways, on
purpose: it refuses domain literals, which SMTP delivers to but almost no mail provider issues, and
non-letter Unicode outside quotes, which SMTPUTF8 permits; non-ASCII letters are taken. It is narrower
than PHP too, since PHP lets through what its lexer does not notice: an embedded NUL byte, a backslash-escaped tab inside quotes,
an empty quoted string glued to an atom; comments; a backslash-escaped `@`; domain literals; non-letter Unicode; a
domain label with a hyphen in the third or fourth position; and a no-break or ideographic space around
the address. An ASCII space or tab fails in both. And it is wider than PHP, whose lexer cannot parse
forms RFC 5322 allows: a quoted string anywhere among the atoms so long as it starts one, an empty
quoted string glued to the end of an atom, a quoted string ending in an escaped backslash, a quoted
emoji, and the fix for #417, a 63-byte label that follows another. A quoted string has to start an
atom, so `a."b"` is valid and `ab"cd"` and `a.b"c"` are not, in both ports. An empty quoted local part
(`""@example.com`) is valid in both. Lengths follow PHP: 254 bytes for the address, no rule for the
local part, a domain of at most 253 bytes and labels of at most 63 bytes measured on the punycode
form. Every case here was run through PHP 8.5.12 with Laravel 13.45; `docs/email-validation.md` lists
them.

The address is validated before any trimming or lowercasing, as PHP does. The hash then uses PHP's
six trim characters and lowercases ASCII only.

The domain goes through `golang.org/x/net/idna` with the lookup profile to measure its labels on the
punycode form. Because that profile silently maps some characters to others (it drops format
characters and turns `。` into `.`), the runes are limited first, and a domain with non-ASCII letters
is decoded back and has to equal the input ignoring case. Nothing may change on the way to the hash.

Every difference from PHP is recorded in the shared fixtures' `differences.json` under the ability
`gravatar.email.validate`, 55 cases, and `TestEmailValidation` pins the rule.

## Consequences

- A user whose PHP application accepted one of these addresses gets `ErrInvalidEmail` after the port.
  The two that can bite a real user are a domain literal and a non-letter character outside ASCII;
  the README and `docs/email-validation.md` name them. The error never contains the address.
- The two ports of this package differ here: the Rust port follows its framework's `email` rule and
  accepts emoji and format characters. Each `parity.toml` states its own reason.
- The Rust port of this package owns the fixtures, so a new edge case goes there first and is synced.
- The one dependency of the root package is `golang.org/x/net`, for IDNA. The framework already
  depends on it, so it adds nothing to an application's graph.

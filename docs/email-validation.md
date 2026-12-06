# Email validation

`URL`, `Hash` and `Exists` check the address first and return `gravatar.ErrInvalidEmail` for an invalid one.

```go
_, err := g.URL("not an address")
errors.Is(err, gravatar.ErrInvalidEmail) // true
```

PHP applies Laravel's `required|email` rule for the same check. The error message never contains the
address.

## The rule

An address is accepted when it:

- is valid UTF-8, not empty, and at most 254 bytes;
- has no control characters, NUL bytes included;
- has a local part and a domain separated by one `@` outside quotes;
- has a local part of dot-separated atoms, each made of letters, digits and ``!#$%&'*+-/=?^_`{|}~``, or a
  quoted string (`"john doe"@example.com`, `"a@b"@example.com`);
- has a domain that is a valid DNS name: labels of letters, digits and hyphens, at most 63 bytes each and
  253 in all once converted to its ASCII (punycode) form.

Letters outside ASCII are accepted in both parts (`jörg@örwell.example`), as in PHP.

## Where Go is narrower

Go's rule is a subset of what the mail standards allow, and of what PHP accepts. It is narrower than
the standards in two ways, and a user with one of these addresses will get `ErrInvalidEmail`:

- **Domain literals** are refused: `postmaster@[127.0.0.1]`, `a@[IPv6:2001:db8::1]`. SMTP delivers to
  them, and PHP accepts them, but a Gravatar account belongs to a person or a mailbox at a named
  domain, and almost no mail provider issues them.
- **Only ASCII letters, digits, hyphens and dots** are accepted outside the quoted local part.
  SMTPUTF8 permits any UTF-8 character, and PHP passes through any non-ASCII character that is not a
  symbol or a control character. Go takes non-ASCII letters, and refuses the rest: fullwidth digits,
  the dot alternatives `。｡．·․`, combining marks, circled digits and roman numerals.

It is also narrower than PHP on input PHP takes by accident. Each item below was checked against PHP
8.5.12 with Laravel 13.45:

- NUL bytes and other control characters;
- comments, such as `(note)` in the local part or the domain;
- backslash escapes outside a quoted string, such as `a\@example.com`;
- a quoted string glued to an unquoted atom: `ab"cd"@example.com` and `a.b"c"@example.com`. PHP
  refuses both, and so does Go;
- `a""@example.com`, an empty quoted string glued to an atom. This is the one glued form PHP accepts:
    its lexer gives an empty quoted string no token, so it never sees the quote;
- some, but not all, whitespace around the address. An ASCII space or a tab before or after it fails
  in both. A no-break space (U+00A0) before or after it, or an ideographic space (U+3000) before it,
  passes in PHP and fails in Go.

So Go is not a superset of PHP's refusals and not a subset of its acceptances: the two rules differ in
both directions.

A quoted string may contain `@` and `.`, so `"a@b"@example.com` is one address.

## Where Go is more permissive

PHP's lexer cannot handle a quoted string that does not end the local part, and it has a bug with
long domain labels. Go follows the RFC in both, so it accepts these forms that PHP rejects:

- A quoted string anywhere among the atoms, so long as it starts one: `"a".b`, `"a".b."c"`.
- A quoted string right before the `@`: `"a"."b"`, `a."b".c`.

(These are local parts; the documentation site publishes no full address.) Each was checked against
PHP 8.5.12 and refused there.

- A quoted string ending in an escaped backslash, `"a\\"@example.com`.
- A 63-byte domain label that follows another label, or that ends the domain after a dot, such as
  `user@<63 a's>.<63 a's>.com`. PHP's validator rejects it because of a bug,
  [egulias/EmailValidator#417](https://github.com/egulias/EmailValidator/issues/417). A single 63-byte
  label as the whole domain works in both.

## Before hashing

The address is validated as given. For the hash, Go then applies PHP's `strtolower(trim($email))`: it
lowercases ASCII letters only and leaves every other character as it is.

| Part of the address | Hashed as |
| --- | --- |
| `Someone` | `someone` |
| `JÖRG` | `jÖrg` |
| `EXAMPLE.COM` | `example.com` |

An address with leading or trailing whitespace fails validation, in Go and in PHP, so trim user input
yourself if you want to accept it.

Next: [Checking that an avatar exists](exists.md).

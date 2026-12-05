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

## Where Go is stricter than PHP

Laravel's rule only asks whether `egulias/email-validator`'s parser finds an error, so PHP accepts some
input that no mail system delivers to. Go agrees with PHP on every deliverable address, and rejects:

- NUL bytes;
- comments, such as `(note)` in the local part or the domain;
- whitespace and Unicode separators, such as a no-break space or an ideographic space, in the address;
- backslash escapes outside a quoted string, such as `a\@example.com`;
- domain literals, such as `a@[127.0.0.1]` and `a@[IPv6:2001:db8::1]`;
- non-letter Unicode: fullwidth digits, the dot alternatives `。｡．·․`, combining marks, circled digits
  and roman numerals.

## Where Go is more permissive

Go accepts two forms that PHP rejects:

- A valid 63-byte domain label that follows another label, such as `user@<63 a's>.<63 a's>.com`. PHP's
  validator rejects it because of a bug,
  [egulias/EmailValidator#417](https://github.com/egulias/EmailValidator/issues/417). A single 63-byte
  label works in both.
- A quoted local part ending in an escaped backslash, `"a\\"@example.com`. RFC 5322 allows it; PHP's
  lexer rejects it.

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

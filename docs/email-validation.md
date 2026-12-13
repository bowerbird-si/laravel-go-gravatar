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

## How the rule differs from PHP's

PHP applies Laravel's `required|email` rule, which only asks whether `egulias/email-validator`'s parser
finds no error. The two rules are **not** a subset of one another: each accepts addresses the other
refuses. Every case below was run through PHP 8.5.12 with Laravel 13.45 and through this package.

### PHP accepts, Go refuses

- **Some whitespace around the address**: a no-break space (U+00A0), an em space (U+2003) or an
  ideographic space (U+3000), before or after it. PHP also accepts an em space in an unquoted
  local part or inside a domain label. An ASCII space or a tab around the address fails in both.
- **An embedded NUL byte or a backslash-escaped tab inside quotes.** Both validators reject the
  tested unquoted tab, CR, LF, ESC, DEL and U+0085 cases.
- **An empty quoted string glued to an atom**, as in `a""@example.com`. Go requires the quoted
  string to be an atom of its own.
- **Comments**, in the local part, in the domain, or standing alone: `a(b)c`, `example(b)`.
- **A backslash-escaped `@`** in an unquoted local part, as in an address written `a` backslash `@`. A
  backslash before an ordinary character fails in both.
- **Domain literals**: `postmaster@[127.0.0.1]`, `a@[IPv6:2001:db8::1]`.
- **Non-letter Unicode**: fullwidth digits, and the dot alternatives `。｡．·․`.
- **A domain label with hyphens in positions three and four**, such as `ab--cd`. Go rejects that
  label under IDNA. Both validators accept `b--c`, whose hyphens are in positions two and three.

### Go accepts, PHP refuses

PHP's lexer cannot parse a quoted string that does not end the local part, and it has a bug with long
domain labels. Go follows RFC 5322 in both:

- A quoted string anywhere among the atoms, so long as it starts one: a local part made of `"a"` then
  `b`, of `"a"` then `"b"`, or of `a` then `"b"` then `c`.
- A quoted string ending in an escaped backslash.
- **A quoted emoji**, such as `"😀"@example.com`, which PHP's lexer refuses inside quotes.
- A 63-byte domain label that follows another label, or that ends the domain after a dot
  ([egulias/EmailValidator#417](https://github.com/egulias/EmailValidator/issues/417)). A single 63-byte
  label as the whole domain works in both.

### Accepted by both

A quoted space, `@` or combining mark; the unquoted punctuation ``!#$%&'*+-/=?^_`{|}~``; non-ASCII
letters, in the local part and in the domain; an empty quoted local part; a dot-separated quoted string
that ends the local part after an unquoted atom, such as `a."b"@example.com`; an uppercase address.

## Before hashing

The address is validated as given. For the hash, Go then applies PHP's `strtolower(trim($email))`: it
lowercases ASCII letters only and leaves every other character as it is.

| Part of the address | Hashed as |
| --- | --- |
| `Someone` | `someone` |
| `JÖRG` | `jÖrg` |
| `EXAMPLE.COM` | `example.com` |

Validation runs before that trim, and it refuses what PHP's rule lets through: an address with a
no-break, em or ideographic space around it fails here and passes in PHP. Trim user input with
`strings.TrimSpace` if you want to accept it as PHP does.

Next: [Checking that an avatar exists](exists.md).

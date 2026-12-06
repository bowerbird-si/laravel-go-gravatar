# laravel-go-gravatar

Build Gravatar avatar URLs from an email address and check whether an avatar exists, in Go and Laravel for Go.

It is a Go port of [`creativeorange/gravatar`](https://github.com/brainpink/gravatar) 1.0.26. One Go
module holds two packages:

- `gravatar`, the library. It doesn't import Laravel for Go and works in any Go program.
- `laravelgravatar`, the Laravel for Go adapter: `GRAVATAR_*` settings, named groups, request helpers and
  a `gravatar` view function.

```go
g, err := gravatar.New(gravatar.Size(200), gravatar.Secure(true))
url, err := g.URL(email)
// https://secure.gravatar.com/avatar/<hash>.jpg?s=200&d=mp&r=g
```

Install the pre-release from the main branch.

| If you want to… | Read |
| --- | --- |
| Install the package and build your first URL | [Getting started](getting-started.md) |
| Set the size, rating, extension, hash or host | [Options](options.md) |
| Choose the image shown when there is no avatar | [Fallbacks](fallbacks.md) |
| Know which addresses are accepted, and how they differ from PHP | [Email validation](email-validation.md) |
| Check whether someone has an avatar | [Checking that an avatar exists](exists.md) |
| Use it in a Laravel for Go app: settings, groups, views, tests | [Laravel for Go](laravel.md) |
| Find the Go equivalent of a PHP call | [Migrating from PHP](migrating-from-php.md) |
| Copy whole recipes: a template, a group, an existence check, a mirror | [Cookbook](cookbook.md) |

## Operations and security

| If you want to… | Read |
| --- | --- |
| Know what the package checks, what it logs, and what is left to you | [Security](security.md) |
| Look up an error and its fix | [Troubleshooting](troubleshooting.md) |

Community package, not affiliated with Laravel.

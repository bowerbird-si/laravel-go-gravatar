# Cookbook

Each recipe is a whole job. The Laravel for Go recipes are one application, and every URL printed
here is produced by a test that runs that application with exactly the settings shown and no
`GRAVATAR_*` variable set: `laravelgravatar/cookbook_test.go`. If a URL on this page were wrong, that
test would fail.

## Show an avatar in a server-rendered page

Register the package, then call the `gravatar` view function on an email. The engine escapes the `&`
between the parameters, so the attribute is valid HTML.

```go
// main.go
func main() {
	pkg, err := laravelgravatar.New()
	if err != nil {
		log.Fatal(err)
	}
	laravel.Run(laravel.Options{
		Packages: []laravel.Package{pkg},
	})
}
```

```html
<!-- resources/views/profile.html -->
<img src="{{gravatar .Email}}">
```

With the default settings the output is:

```html
<img src="https://www.gravatar.com/avatar/<hash>.jpg?s=80&amp;d=mp&amp;r=g">
```

The address is lowercased and trimmed before hashing, as PHP does.

## Build a URL in a handler

Use `laravelgravatar.From(r)` for the application's default group. It never fails to build: the
package was validated at startup, so the only error is the address.

```go
route.Get("/avatar", func(r *web.Request) *web.Response {
	u, err := laravelgravatar.From(r).URL(r.URL.Query().Get("email"))
	if err != nil {
		return web.Text("") // an invalid address: show your own placeholder
	}
	return web.Redirect(u)
})
```

## Change a setting for one URL

Pass options to the package-level helpers. They apply to that call only, and win over every other
setting.

```go
u, err := laravelgravatar.URL(r, email, gravatar.Size(200))
// https://www.gravatar.com/avatar/<hash>.jpg?s=200&d=mp&r=g
```

The host and the rating are still the default group's: only the size changed.

## Add a named group

A group is a set of options with a name. Define it before `Register` runs; the set of groups is fixed
once the application has started.

```go
pkg, err := laravelgravatar.New()
if err != nil {
	log.Fatal(err)
}
pkg, err = pkg.WithGroup("small", gravatar.Size(40), gravatar.Fallback(gravatar.FallbackIdenticon))
if err != nil {
	log.Fatal(err)
}
```

The group keeps every setting of the default group it does not change, and replaces the rest: `small`
has the default host and rating, and its own size and fallback. Handle the lookup error before you use
the value, because a failed lookup returns a `Gravatar` that has no settings:

```go
g, err := laravelgravatar.Group(r, "small")
if err != nil {
	return web.Text("unknown-group") // the error does not repeat the name
}
u, err := g.URL(email)
if err != nil {
	return web.Fail(err)
}
// https://www.gravatar.com/avatar/<hash>.jpg?s=40&d=identicon&r=g
```

In a template, the group is the function's second argument:

```html
<!-- resources/views/groups.html -->
<img src="{{gravatar .Email "small"}}">
```

A name that is not a group returns `ErrUnknownGroup`. Never build the name from a request without
checking it against a list of your own; the error is safe to log, but an unknown group is a wrong page.

## Check whether an avatar exists

`Exists` sends one `HEAD` request. It returns `true` for an avatar, `false` for none, and an error for
everything else, so an outage never looks like a missing avatar.

```go
ok, err := laravelgravatar.Exists(r, email)
switch {
case errors.Is(err, gravatar.ErrRequestTimeout),
	errors.Is(err, gravatar.ErrRequestFailed):
	// Gravatar is unreachable: unknown, not "no avatar". Show your own image.
case err != nil:
	// ErrInvalidEmail, or a status such as a redirect.
case ok:
	// The address has an avatar.
default:
	// The address has none: use your fallback.
}
```

If you want PHP's result, where every failure is `false`, treat any error as `false`.

## Keep hashes you stored as MD5

PHP's `creativeorange/gravatar` 1.0.26 and this port both hash with SHA-256, so the same address gives
the same URL and there is nothing to migrate. Use MD5 only for hashes your application stored from an
older integration that hashed with MD5. Change the algorithm for the whole application:

```sh
GRAVATAR_HASH=md5
```

or for one group, in code:

```go
gravatar.HashAlgorithm(gravatar.MD5)
```

This package does not promise that Gravatar keeps serving MD5: it served the URLs when this was last
checked, and its documentation describes SHA-256. Prefer SHA-256 unless you have stored MD5 hashes.

## Use a mirror or a test server

`BaseURL` sends the avatar request to another host. It must be an http or https URL; its path may be
left out, and it may hold no query, fragment or percent-escape. Set it in code or in the environment, never from a
request, because it chooses where your application connects.

```go
pkg, err := laravelgravatar.New(gravatar.Secure(false), gravatar.BaseURL("https://avatars.example.com/avatar"))
```

The hash is always a path segment of its own under that prefix:

```text
https://avatars.example.com/avatar/<hash>.jpg?s=80&d=mp&r=g
```

## Test code that calls Exists

The probe does not go through Laravel's HTTP client, so `httpclienttest` fakes do not see it. Give the
package a client of your own. [Testing Exists](laravel.md#testing-exists) has the stand-in to copy.

Next: [Security](security.md).

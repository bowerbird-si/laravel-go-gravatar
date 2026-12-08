// Package gravatar is a Go port of creativeorange/gravatar: it builds Gravatar
// avatar URLs from email addresses and checks whether an avatar exists.
//
// Values of [Gravatar] are immutable and safe for concurrent use. Its zero
// value applies the defaults of creativeorange/gravatar's config/gravatar.php
// (size 80, fallback "mp", public HTTPS host, rating "g", extension "jpg",
// SHA-256 hash).
//
// For Laravel for Go applications, see the laravelgravatar subpackage.
//
// Community package, not affiliated with Laravel.
package gravatar

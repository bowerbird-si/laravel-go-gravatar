// Package install replaces http.DefaultTransport before gravatar initializes.
package install

import "net/http"

type replacement struct{}

func (replacement) RoundTrip(*http.Request) (*http.Response, error) {
	panic("the probe used the process-wide transport")
}

func init() {
	http.DefaultTransport = replacement{}
}

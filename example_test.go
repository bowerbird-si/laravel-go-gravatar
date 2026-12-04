package gravatar_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-gravatar"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(gravatar.Version != "")
	// Output: true
}

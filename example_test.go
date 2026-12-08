package gravatar_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-gravatar"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	g, err := gravatar.New(gravatar.Size(200), gravatar.Secure(true))
	if err != nil {
		log.Fatal(err)
	}

	url, err := g.URL("Someone@Example.com")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(url)
	// Output:
	// https://secure.gravatar.com/avatar/72497f475e4f76d0b28f57c73a084ece576d170874eba3ee2609d9afe4b71aab.jpg?s=200&d=mp&r=g
}

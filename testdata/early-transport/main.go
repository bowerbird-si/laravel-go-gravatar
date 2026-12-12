package main

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"

	// The package path sorts before gravatar when Go initializes imports.
	_ "example.invalid/early-transport/install"
	"github.com/bowerbird-si/laravel-go-gravatar"
)

func main() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	g, err := gravatar.New(gravatar.BaseURL(srv.URL))
	if err != nil {
		log.Fatal(err)
	}
	if ok, err := g.Exists(context.Background(), "someone@example.com"); !ok || err != nil {
		log.Fatalf("probe = %v, %v", ok, err)
	}
}

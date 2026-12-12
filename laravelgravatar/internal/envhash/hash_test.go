package envhash

import (
	"crypto/fips140"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-gravatar"
)

func TestFIPSRejectedHashNamesEnvironmentVariable(t *testing.T) {
	// Laravel's Redis queue initializes SHA-1 scripts before a test can run.
	// This package contains the same environment parsing without that import.
	if os.Getenv("GRAVATAR_TEST_STRICT_FIPS") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestFIPSRejectedHashNamesEnvironmentVariable$")
		cmd.Env = append(os.Environ(), "GODEBUG=fips140=only", "GRAVATAR_TEST_STRICT_FIPS=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("strict FIPS subprocess: %v\n%s", err, out)
		}
		return
	}
	if !fips140.Enforced() {
		t.Fatal("strict FIPS subprocess has enforcement disabled")
	}
	if _, err := Option("SHA256"); err != nil {
		t.Fatalf("SHA256 should remain available: %v", err)
	}
	const hash = "mD5"
	if _, err := Option(hash); !errors.Is(err, gravatar.ErrInvalidOption) ||
		!strings.Contains(err.Error(), "GRAVATAR_HASH") ||
		strings.Contains(strings.ToLower(err.Error()), strings.ToLower(hash)) {
		t.Fatalf("FIPS startup error must name the variable and redact the value: %v", err)
	}
}

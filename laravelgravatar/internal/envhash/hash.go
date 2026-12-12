// Package envhash translates the Laravel adapter's GRAVATAR_HASH setting.
package envhash

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-gravatar"
)

// Option validates GRAVATAR_HASH and returns the option it selects.
func Option(value string) (gravatar.Option, error) {
	switch strings.ToLower(value) {
	case "sha256":
		return gravatar.HashAlgorithm(gravatar.SHA256), nil
	case "md5":
		opt := gravatar.HashAlgorithm(gravatar.MD5)
		if _, err := gravatar.New(opt); err != nil {
			return gravatar.Option{}, fmt.Errorf("%w: GRAVATAR_HASH selects an algorithm unavailable under the runtime's FIPS settings", gravatar.ErrInvalidOption)
		}
		return opt, nil
	default:
		return gravatar.Option{}, fmt.Errorf("%w: GRAVATAR_HASH must be sha256 or md5", gravatar.ErrInvalidOption)
	}
}

package gravatar

import (
	"context"
	"crypto/md5" //nolint:gosec // MD5 is an opt-in legacy Gravatar hash algorithm, not a security primitive.
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Gravatar base URLs, size bounds, and defaults matching
// creativeorange/gravatar v1.0.26.
const (
	// PublicBaseURL is the avatar base URL used when Secure is false (default).
	PublicBaseURL = "https://www.gravatar.com/avatar/"
	// SecureBaseURL is the avatar base URL used when Secure is true.
	SecureBaseURL = "https://secure.gravatar.com/avatar/"

	// MinSize is the smallest avatar size in pixels that Gravatar serves.
	MinSize = 1
	// MaxSize is the largest avatar size in pixels that Gravatar serves.
	MaxSize = 2048

	// DefaultSize is the default pixel dimension (PHP config/gravatar.php size).
	DefaultSize = 80
	// DefaultExtension is the default file extension (PHP forceExtension).
	DefaultExtension = "jpg"
	// DefaultTimeout bounds each Exists request unless ctx has an earlier deadline.
	DefaultTimeout = 5 * time.Second
)

// Named fallback values for the Gravatar d query parameter.
const (
	FallbackMysteryPerson = "mp"
	FallbackIdenticon     = "identicon"
	FallbackMonsterID     = "monsterid"
	FallbackWavatar       = "wavatar"
	FallbackRetro         = "retro"
	FallbackRobohash      = "robohash"
	FallbackBlank         = "blank"
	FallbackNotFound      = "404"
)

// Rating is the maximum content rating for an avatar (PHP maximumRating, r query parameter).
type Rating string

// Supported Gravatar ratings.
const (
	RatingG  Rating = "g"
	RatingPG Rating = "pg"
	RatingR  Rating = "r"
	RatingX  Rating = "x"
)

// Algorithm selects how a normalized email address is hashed.
type Algorithm uint8

// Supported email hash algorithms.
const (
	// SHA256 is the default algorithm, matching creativeorange/gravatar v1.0.26.
	SHA256 Algorithm = iota + 1
	// MD5 is the legacy algorithm, for callers whose stored hashes are MD5.
	// Gravatar served an MD5-hashed avatar when this was checked on 5 December
	// 2026, but its documentation describes SHA-256 alone and does not
	// promise MD5, so take it as a path with no guarantee behind it.
	MD5
)

// Sentinel errors returned by this package. Check with errors.Is.
//
// Each invalid-option error also matches [ErrInvalidOption], so a caller can
// handle any bad option alike or tell one kind from another.
//
// No error contains a value the caller supplied as a string: not an email
// address, not a group name, not a rating, an extension or a port. Such a
// value can be anything, including the hash of an address, and an error ends
// up in a log. The sentinel and a fixed sentence say which option is wrong
// and how; numbers, which cannot carry text, are included.
var (
	// ErrInvalidEmail reports that an email address failed validation.
	// Error messages never contain the email address.
	ErrInvalidEmail = errors.New("gravatar: invalid email address")
	// ErrInvalidOption reports an invalid or nil configuration option.
	ErrInvalidOption = errors.New("gravatar: invalid option")
	// ErrInvalidSize reports a size that is negative or above [MaxSize].
	ErrInvalidSize = optionError{"size"}
	// ErrInvalidRating reports a maximum rating other than g, pg, r, and x.
	ErrInvalidRating = optionError{"rating"}
	// ErrInvalidExtension reports a file extension that is not a JPEG, PNG,
	// GIF, or WebP name.
	ErrInvalidExtension = optionError{"extension"}
	// ErrInvalidFallback reports a fallback that is neither a Gravatar default
	// image, "404", nor an acceptable http or https URL.
	ErrInvalidFallback = optionError{"fallback"}
	// ErrInvalidBaseURL reports a base URL that is not an absolute http or
	// https URL without userinfo, query, or fragment.
	ErrInvalidBaseURL = optionError{"base URL"}
	// ErrInvalidGroupName reports a group name that is not 1 to 64 ASCII
	// letters, digits, hyphens, or underscores, or that reuses "default".
	ErrInvalidGroupName = optionError{"group name"}
	// ErrUnknownGroup reports a named configuration group that is not defined.
	// PHP throws a TypeError for it on PHP 8.
	ErrUnknownGroup = errors.New("gravatar: unknown config group")
	// ErrUnexpectedStatus reports that Exists received an HTTP status other than 200 or 404.
	ErrUnexpectedStatus = errors.New("gravatar: unexpected response status")
	// ErrRequestCancelled reports that Exists stopped because its context was
	// cancelled. The error also matches context.Canceled.
	ErrRequestCancelled = errors.New("gravatar: request cancelled")
	// ErrRequestTimeout reports that Exists ran out of time: its context's
	// deadline, the Timeout option, or a timeout reported by the client. The
	// error also matches context.DeadlineExceeded.
	ErrRequestTimeout = errors.New("gravatar: request timed out")
	// ErrRequestFailed reports that Exists could not reach Gravatar: a DNS,
	// connection or TLS failure. The error carries no detail from the
	// transport, because that can contain the request URL and so the hash of
	// the address.
	ErrRequestFailed = errors.New("gravatar: request failed")
)

// transportError is one of the three request errors above. It wraps the
// context's cause when there is one, so errors.Is still finds context.Canceled
// and context.DeadlineExceeded, and nothing else.
type transportError struct {
	kind  error
	cause error // context.Canceled, context.DeadlineExceeded, or nil
}

func (e *transportError) Error() string {
	if e.cause == nil {
		return e.kind.Error()
	}
	return e.kind.Error() + ": " + e.cause.Error()
}

func (e *transportError) Unwrap() error {
	if e.cause != nil {
		return errors.Join(e.kind, e.cause)
	}
	return e.kind
}

// categorizeRequestError replaces a transport's error with one of the three
// request errors. Nothing the transport said is kept: a message can hold the
// request URL, and so the hash of the address. ctx is the caller's context and
// reqCtx the one the request ran with, which is ctx or one bounded by Timeout.
func categorizeRequestError(err error, ctx, reqCtx context.Context) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(reqCtx.Err(), context.Canceled):
		return &transportError{kind: ErrRequestCancelled, cause: context.Canceled}
	case errors.Is(reqCtx.Err(), context.DeadlineExceeded):
		return &transportError{kind: ErrRequestTimeout, cause: context.DeadlineExceeded}
	case errors.Is(err, context.Canceled):
		return &transportError{kind: ErrRequestCancelled, cause: context.Canceled}
	case errors.Is(err, context.DeadlineExceeded):
		return &transportError{kind: ErrRequestTimeout, cause: context.DeadlineExceeded}
	case isTimeout(err):
		// A client's own timeout error, such as a dial or TLS deadline, which
		// does not wrap context.DeadlineExceeded.
		return &transportError{kind: ErrRequestTimeout, cause: context.DeadlineExceeded}
	default:
		return &transportError{kind: ErrRequestFailed}
	}
}

// isTimeout reports whether err is, or wraps, an error that says it timed out.
// It is checked by type, never by message.
func isTimeout(err error) bool {
	var timedOut interface{ Timeout() bool }
	return errors.As(err, &timedOut) && timedOut.Timeout()
}

// MaxGroupNameLen is the longest group name ValidGroupName accepts.
const MaxGroupNameLen = 64

// ValidGroupName reports whether name can name a configuration group, as
// laravelgravatar's WithGroup requires: 1 to [MaxGroupNameLen] ASCII letters,
// digits, hyphens, or underscores, and not "default", which names the default
// group. It returns [ErrInvalidGroupName], which also matches
// [ErrInvalidOption], for any other name.
//
// Only ASCII is accepted, so no Unicode look-alike can stand in for another
// group's name, and a dot is refused because PHP reads a dotted group name
// through Laravel's dot notation, reaching into a nested array.
func ValidGroupName(name string) error {
	if name == "default" || name == "" {
		// The name is not repeated: a template can pass anything as a group
		// name, and an error ends up in a log.
		return fmt.Errorf("%w: the default group's name cannot be reused, and a name cannot be empty", ErrInvalidGroupName)
	}
	if len(name) > MaxGroupNameLen {
		return fmt.Errorf("%w: a group name is at most %d characters", ErrInvalidGroupName, MaxGroupNameLen)
	}
	for i := range len(name) {
		if c := name[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return fmt.Errorf("%w: use ASCII letters, digits, hyphens and underscores", ErrInvalidGroupName)
		}
	}
	return nil
}

// optionError is an invalid-option error of one kind. It matches both itself
// and [ErrInvalidOption].
type optionError struct{ kind string }

func (e optionError) Error() string { return "gravatar: invalid " + e.kind }

func (optionError) Is(target error) bool { return target == ErrInvalidOption }

const (
	userAgent        = "laravel-go-gravatar"
	maxHeadDrainSize = 4096
)

// defaultHTTPClient sends the probe when no client is supplied. It owns its
// transport and never reads http.DefaultTransport, which any other package
// can replace in an init function: a replacement must neither receive the
// request nor see its URL, which contains the hash, and it must not be able
// to make this package fail to import or to supply hooks of its own.
//
// The settings are the standard ones, written out here: the proxy comes from
// HTTP_PROXY, HTTPS_PROXY and NO_PROXY. Connections are not kept alive after
// a response. A kept-alive connection has a reader waiting for the peer's
// next bytes, and Go logs what a peer sends after a response ("Unparseable
// HTTP response" quotes the bytes), so a hostile peer could put the digest
// into the process log. With keep-alives off the connection is closed as
// soon as the response is read. The probe is one small HEAD, so the cost is
// a new connection per call.
//
// Redirects are not followed: a 3xx answer is returned to the caller.
var defaultHTTPClient = newDefaultHTTPClient()

func newDefaultHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		// The proxy is chosen for the authority as the base URL wrote it, and
		// again for the same address in its canonical form: a NO_PROXY rule is
		// matched against the host as a string, so a rule written for either
		// spelling is honoured (proxyForProbe). The address is dialled in its
		// canonical form (dialDottedIPv4).
		Proxy:                 proxyForProbe,
		DialContext:           dialDottedIPv4(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          1,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// dialDottedIPv4 dials as the dialer does, with an IPv4 address written with
// the root dot, "127.0.0.1.", dialled in its canonical form. Go does not
// resolve a dotted IPv4 literal, so the address as written would not connect;
// and the base URL keeps the written form, because NO_PROXY is matched against
// the host as a string, and a rule the user wrote for "192.0.2.41." must match
// as much as one written for the plain address.
func dialDottedIPv4(dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(host, ".") {
			if ip := net.ParseIP(strings.TrimSuffix(host, ".")); ip != nil && ip.To4() != nil {
				addr = net.JoinHostPort(ip.String(), port)
			}
		}
		return dialer.DialContext(ctx, network, addr)
	}
}

// proxyForProbe is the probe's proxy selector: Go's http.ProxyFromEnvironment,
// asked about the authority as the base URL wrote it and, for an IPv4 address
// written with the root dot, about the same address in its canonical form.
// NO_PROXY is matched against the host as a string, so "192.0.2.41." is a
// hostname to it: a rule written for the plain address, or for a CIDR that
// contains it, would not match, and the probe, whose URL carries the hash,
// would be sent to the proxy against the user's rule. Go's own bypass for
// 127.0.0.1 is such a rule. A bypass by either spelling is a bypass.
func proxyForProbe(req *http.Request) (*url.URL, error) {
	proxy, err := http.ProxyFromEnvironment(req)
	if err != nil || proxy == nil {
		return proxy, err
	}
	canonical, ok := canonicalIPv4Authority(req.URL.Host)
	if !ok {
		return proxy, nil
	}
	twin := req.Clone(req.Context())
	twin.URL.Host = canonical
	return http.ProxyFromEnvironment(twin)
}

// canonicalIPv4Authority reports the IPv4 address in hostport without its root
// dot, when hostport is a dotted IPv4 address with or without a port.
func canonicalIPv4Authority(hostport string) (string, bool) {
	host := hostport
	port := ""
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		host, port = h, p
	}
	if !strings.HasSuffix(host, ".") {
		return "", false
	}
	ip := net.ParseIP(strings.TrimSuffix(host, "."))
	if ip == nil || ip.To4() == nil {
		return "", false
	}
	if port != "" {
		return net.JoinHostPort(ip.String(), port), true
	}
	return ip.String(), true
}

// Doer sends one HTTP request. *http.Client satisfies it. Implementations
// passed to [HTTPClient] must be safe for concurrent use.
//
// When a Doer returns a response together with an error, the contract is that
// the response's body is still open, so that [Gravatar.Exists] can close it;
// a Doer that has already closed it should return no response, as http.Client
// does. Exists never reads a body returned with an error.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Gravatar holds immutable URL and existence-check settings. Its zero value
// uses the upstream creativeorange/gravatar v1.0.26 defaults and is safe for
// concurrent use. Do not compare Gravatar values with ==.
type Gravatar struct {
	_           [0]func()
	initialized bool
	cfg         config
}

type config struct {
	size         int
	fallback     string
	baseURL      string
	rating       Rating
	forceDefault bool
	extension    string
	algorithm    Algorithm
	client       Doer
	timeout      time.Duration
}

func defaultConfig() config {
	return config{
		size:      DefaultSize,
		fallback:  FallbackMysteryPerson,
		baseURL:   PublicBaseURL,
		rating:    RatingG,
		extension: DefaultExtension,
		algorithm: SHA256,
		client:    defaultHTTPClient,
		timeout:   DefaultTimeout,
	}
}

func (g Gravatar) resolved() config {
	if !g.initialized {
		return defaultConfig()
	}
	return g.cfg
}

// New returns a Gravatar with opts applied in order over the default settings.
func New(opts ...Option) (Gravatar, error) {
	return Gravatar{}.With(opts...)
}

// With returns a copy of g with opts applied in order. It never mutates g.
func (g Gravatar) With(opts ...Option) (Gravatar, error) {
	cfg := g.resolved()
	for _, opt := range opts {
		if opt.apply == nil {
			return Gravatar{}, fmt.Errorf("%w: zero option", ErrInvalidOption)
		}
		if err := opt.apply(&cfg); err != nil {
			return Gravatar{}, err
		}
	}
	return Gravatar{
		initialized: true,
		cfg:         cfg,
	}, nil
}

// Hash validates email and returns the lowercase hex hash of the normalized
// address using the configured [Algorithm] (SHA-256 by default).
//
// Equivalent to PHP creativeorange/gravatar's internal hashEmail().
func (g Gravatar) Hash(email string) (string, error) {
	if !validEmail(email) {
		return "", ErrInvalidEmail
	}
	digest, err := hashNormalized(normalizeEmail(email), g.resolved().algorithm)
	if err != nil {
		return "", err
	}
	return digest, nil
}

// URL validates email and returns its Gravatar avatar URL.
//
// Query parameters are emitted in PHP's order (s, d, r, forcedefault) with
// RFC 1738 percent-encoding matching PHP http_build_query. Empty query strings
// omit the trailing "?".
//
// Equivalent to PHP Gravatar::get($email).
func (g Gravatar) URL(email string) (string, error) {
	cfg := g.resolved()
	if !validEmail(email) {
		return "", ErrInvalidEmail
	}
	digest, err := hashNormalized(normalizeEmail(email), cfg.algorithm)
	if err != nil {
		return "", err
	}
	return buildURL(cfg, digest), nil
}

// Exists checks whether Gravatar has an avatar for email by sending an HTTP
// HEAD request with d=404 and without forcedefault, while keeping the
// configured maximum rating (r). A 200 status returns (true, nil); a 404
// status returns (false, nil), which can also occur when an avatar exists but
// exceeds the configured rating. Any other status returns (false,
// ErrUnexpectedStatus) when the client returns the response. A redirect whose
// Location cannot be parsed is ErrRequestFailed instead: Go's client follows
// nothing and returns no response for it. A 101 Switching Protocols answer is
// closed without being read and is ErrUnexpectedStatus.
//
// With the built-in client no redirect is followed. A client supplied with
// [HTTPClient] sets its own redirect and retry policy.
//
// Equivalent to PHP Gravatar::exists($email).
func (g Gravatar) Exists(ctx context.Context, email string) (bool, error) {
	if ctx == nil {
		return false, fmt.Errorf("%w: nil context", ErrInvalidOption)
	}
	cfg := g.resolved()
	if !validEmail(email) {
		return false, ErrInvalidEmail
	}
	digest, err := hashNormalized(normalizeEmail(email), cfg.algorithm)
	if err != nil {
		return false, err
	}

	probeCfg := cfg
	probeCfg.fallback = FallbackNotFound
	probeCfg.forceDefault = false
	probeURL := buildURL(probeCfg, digest)

	reqCtx := ctx
	var cancel context.CancelFunc
	if cfg.timeout > 0 {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > cfg.timeout {
			reqCtx, cancel = context.WithTimeout(ctx, cfg.timeout)
			defer cancel()
		}
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, probeURL, nil)
	if err != nil {
		return false, categorizeRequestError(err, ctx, reqCtx)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := cfg.client.Do(req)
	if err != nil {
		// http.Client closes the body itself before returning a response
		// with an error, as when its CheckRedirect rejects a redirect: that
		// body is not read or closed again. A Doer of any other kind may
		// return an open body with an error. The contract for Doer is that
		// such a body is still open, and Exists closes it unread.
		if _, isClient := cfg.client.(*http.Client); !isClient && resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return false, categorizeRequestError(err, ctx, reqCtx)
	}
	if resp == nil {
		return false, fmt.Errorf("%w: nil response", ErrUnexpectedStatus)
	}
	// The status is read before the body. A 101 Switching Protocols answer
	// makes Go hand the switched connection over as the body, and reading it
	// is no longer bounded by the request's context: a peer that answers 101
	// and then stays silent could hold Exists past its deadline. So a
	// protocol switch is closed without being read.
	if resp.StatusCode == http.StatusSwitchingProtocols {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		return false, fmt.Errorf("%w: HTTP %d", ErrUnexpectedStatus, resp.StatusCode)
	}
	if resp.Body != nil {
		// A cap on bytes read, not on time: a peer that sends nothing holds
		// the connection until the deadline ends the request.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxHeadDrainSize))
		_ = resp.Body.Close()
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("%w: HTTP %d", ErrUnexpectedStatus, resp.StatusCode)
	}
}

// hashNormalized hashes the normalized address with alg. MD5 is checked
// here, where it is computed, and not only when the option is applied: Go's
// FIPS 140 enforcement can be relaxed for a scope (fips140.WithoutEnforcement),
// so a Gravatar may be built with MD5 where it is allowed and used where it
// is not. Where the runtime refuses MD5 the result is [ErrInvalidOption],
// and the error names neither the address nor the digest.
func hashNormalized(normalized string, alg Algorithm) (string, error) {
	switch alg {
	case MD5:
		if !md5Available() {
			return "", fmt.Errorf("%w: MD5 is not allowed by this Go runtime's FIPS settings", ErrInvalidOption)
		}
		sum := md5.Sum([]byte(normalized)) //nolint:gosec // Opt-in legacy Gravatar MD5 hash.
		return hex.EncodeToString(sum[:]), nil
	default:
		sum := sha256.Sum256([]byte(normalized))
		return hex.EncodeToString(sum[:]), nil
	}
}

func buildURL(cfg config, digest string) string {
	var b strings.Builder
	b.Grow(len(cfg.baseURL) + len(digest) + len(cfg.extension) + 48)
	b.WriteString(cfg.baseURL)
	b.WriteString(digest)
	if cfg.extension != "" {
		b.WriteByte('.')
		b.WriteString(cfg.extension)
	}

	hasParam := false
	writeParam := func(key, val string) {
		if !hasParam {
			b.WriteByte('?')
			hasParam = true
		} else {
			b.WriteByte('&')
		}
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(val)
	}

	if cfg.size > 0 {
		writeParam("s", fmt.Sprintf("%d", cfg.size))
	}
	if cfg.fallback != "" {
		writeParam("d", phpURLEncode(cfg.fallback))
	}
	if cfg.rating != "" {
		writeParam("r", string(cfg.rating))
	}
	if cfg.forceDefault {
		writeParam("forcedefault", "y")
	}

	return b.String()
}

// phpURLEncode matches PHP urlencode / http_build_query (PHP_QUERY_RFC1738):
// A-Z, a-z, 0-9, '-', '_', '.' remain literal, space becomes '+', and every
// other byte (including '~' and '*') is encoded as uppercase %XX.
func phpURLEncode(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := range len(s) {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
			continue
		}
		if c == ' ' {
			b.WriteByte('+')
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

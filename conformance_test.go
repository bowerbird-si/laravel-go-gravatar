package gravatar

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The PHP fixtures this port is checked against belong to the Rust port of
// creativeorange/gravatar, which generates them with the pinned PHP package.
// `scripts/kit parity sync` copies them to conformanceDir; they are never
// edited in this repository.

const (
	conformanceDir    = "testdata/conformance"
	conformanceFormat = 1
)

// fixtureFiles are the fixture files that hold cases, in a stable order.
var fixtureFiles = []string{"urls", "fallbacks", "emails", "exists", "sequences"}

// phpResult is what the pinned PHP package returned for one call.
type phpResult struct {
	OK           bool            `json:"ok"`
	Value        json.RawMessage `json:"value"` // a JSON string or null
	ErrorClass   string          `json:"error_class"`
	RequestedURL string          `json:"requested_url"`
	RequestCount int             `json:"request_count"`
}

// text returns the PHP value as a string.
func (r phpResult) text() string {
	var s string
	_ = json.Unmarshal(r.Value, &s)
	return s
}

// fixtureInput is one call to the PHP package: Gravatar::get, a fluent
// fallback() followed by get(), the bare hash, or Gravatar::exists with the
// response status lines get_headers() recorded.
type fixtureInput struct {
	Op       string          `json:"op"`
	Email    string          `json:"email"`
	EmailHex string          `json:"email_hex"`
	Group    *string         `json:"group"`
	Fallback string          `json:"fallback"`
	Inline   json.RawMessage `json:"inline"`
	Config   json.RawMessage `json:"config"`
	// ReplaceConfig: the config is the whole file, as an application that
	// publishes config/gravatar.php has it. Without it, Laravel's
	// mergeConfigFrom fills in the settings a group leaves out from the
	// shipped config.
	ReplaceConfig bool            `json:"replace_config"`
	Headers       json.RawMessage `json:"headers"`
}

type fixtureCase struct {
	ID     string          `json:"id"`
	Ref    string          `json:"-"` // "<file>.json#<id>", set while loading
	Input  json.RawMessage `json:"input"`
	PHP    phpResult       `json:"php"`
	Config json.RawMessage `json:"config"` // sequences only
	Steps  []struct {
		// A step is one call: the input's own fields sit directly in "step"
		// beside PHP's result for them.
		Step fixtureInput `json:"step"`
		PHP  phpResult    `json:"php"`
	} `json:"steps"`
}

// portResult is the fixture vocabulary for what a port returns instead of
// PHP: {"url": ...}, {"error": "invalid-email" | "unknown-group" |
// "invalid-fallback" | "invalid-rating" | "invalid-size" |
// "invalid-extension" | "invalid-group-name"}, {"exists": {"url": ..., "result": "true" | "false" |
// "error"}}, or {"steps": [...]} for a sequence.
type portResult struct {
	URL    *string          `json:"url"`
	Error  string           `json:"error"`
	Exists *portExists      `json:"exists"`
	Steps  []portStepResult `json:"steps"`
}

type portExists struct {
	URL    string `json:"url"`
	Result string `json:"result"`
}

type portStepResult struct {
	URL    *string     `json:"url"`
	Error  string      `json:"error"`
	Exists *portExists `json:"exists"`
}

type difference struct {
	Case    string          `json:"case"`
	Ability string          `json:"ability"`
	Port    json.RawMessage `json:"port"`
	Rust    json.RawMessage `json:"rust"`
	Go      json.RawMessage `json:"go"`
}

type fixtureSet struct {
	manifest struct {
		FormatVersion int `json:"format_version"`
		CaseCount     int `json:"case_count"`
	}
	cases map[string]fixtureCase // by ref
	diffs map[string]difference  // by ref
}

func loadFixtures(t *testing.T) fixtureSet {
	t.Helper()
	read := func(name string, into any) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(conformanceDir, name))
		if err != nil {
			t.Fatalf("fixture %s is missing; run scripts/kit parity sync: %v", name, err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("fixture %s does not decode: %v", name, err)
		}
	}
	set := fixtureSet{cases: map[string]fixtureCase{}, diffs: map[string]difference{}}
	read("manifest.json", &set.manifest)
	if set.manifest.FormatVersion != conformanceFormat {
		t.Fatalf("fixtures are format_version %d but this runner understands %d; update the runner",
			set.manifest.FormatVersion, conformanceFormat)
	}
	var doc struct {
		Differences []difference `json:"differences"`
	}
	read("differences.json", &doc)
	for _, d := range doc.Differences {
		if _, dup := set.diffs[d.Case]; dup {
			t.Fatalf("differences.json lists %q twice", d.Case)
		}
		set.diffs[d.Case] = d
	}
	for _, name := range fixtureFiles {
		var file struct {
			GeneratedBy struct {
				FormatVersion int `json:"format_version"`
			} `json:"generated_by"`
			Cases []fixtureCase `json:"cases"`
		}
		read(name+".json", &file)
		if file.GeneratedBy.FormatVersion != conformanceFormat {
			t.Fatalf("%s.json is format_version %d, want %d", name, file.GeneratedBy.FormatVersion, conformanceFormat)
		}
		for _, c := range file.Cases {
			if c.ID == "" {
				t.Fatalf("%s.json has a case without an id", name)
			}
			c.Ref = name + ".json#" + c.ID
			if _, dup := set.cases[c.Ref]; dup {
				t.Fatalf("duplicate case id %q", c.ID)
			}
			set.cases[c.Ref] = c
		}
	}
	if len(set.cases) != set.manifest.CaseCount {
		t.Fatalf("the fixture files hold %d cases but manifest.json records %d", len(set.cases), set.manifest.CaseCount)
	}
	// Every differences entry must point at a case: a stale entry would hide a
	// divergence that is no longer checked.
	for ref := range set.diffs {
		if _, ok := set.cases[ref]; !ok {
			t.Errorf("differences.json lists %q, which is not a case in the fixtures", ref)
		}
	}
	return set
}

// TestConformance replays every PHP fixture case through this port. A case
// listed in differences.json must give this port's recorded result; every
// other case must give PHP's result. A failure names the case.
func TestConformance(t *testing.T) {
	if _, err := os.Stat(conformanceDir); err != nil {
		t.Fatalf("%s is missing; run scripts/kit parity sync", conformanceDir)
	}
	set := loadFixtures(t)
	refs := make([]string, 0, len(set.cases))
	for ref := range set.cases {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		c := set.cases[ref]
		d, listed := set.diffs[ref]
		t.Run(ref, func(t *testing.T) {
			// A listed case must give the recorded port result. A case that
			// is not listed, or that records only the Rust port's result,
			// must give PHP's result.
			exp, portDiffers := portExpectation(t, ref, d)
			replay(t, c, exp, listed && portDiffers)
		})
	}
}

// portExpectation resolves what this port must return for a listed case: the
// `go` value when there is one, else the shared `port` value. It returns ok
// false when there is neither, because an entry that records only the Rust
// port's result means the other port matches PHP, so the case is checked
// against PHP's own result instead.
func portExpectation(t *testing.T, ref string, d difference) (portResult, bool) {
	t.Helper()
	raw := d.Go
	if len(raw) == 0 {
		raw = d.Port
	}
	if len(raw) == 0 {
		return portResult{}, false // only the Rust port differs: this port must match PHP
	}
	var p portResult
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("differences.json %q: value does not decode: %v", ref, err)
	}
	return p, true
}

// replay runs one case. listed says whether differences.json records the
// case: then the port must give exp, otherwise it must give PHP's result.
func replay(t *testing.T, c fixtureCase, exp portResult, listed bool) {
	t.Helper()
	if len(c.Steps) > 0 {
		replaySequence(t, c, exp, listed)
		return
	}
	var in fixtureInput
	if err := json.Unmarshal(c.Input, &in); err != nil {
		t.Fatalf("input does not decode: %v", err)
	}
	got := call(t, in, c.Config, nil)
	if listed {
		assertPortStep(t, portStepResult{URL: exp.URL, Error: exp.Error, Exists: exp.Exists}, got)
		return
	}
	assertPHP(t, c.PHP, got, in)
}

// replaySequence runs the steps of a sequence. PHP runs them on one singleton,
// whose stored fallback leaks from one call to the next; a Gravatar value is
// immutable here, so every step starts from the case's configuration.
func replaySequence(t *testing.T, c fixtureCase, exp portResult, listed bool) {
	t.Helper()
	if listed && len(exp.Steps) != len(c.Steps) {
		t.Fatalf("differences.json records %d steps for a %d-step sequence", len(exp.Steps), len(c.Steps))
	}
	for i, s := range c.Steps {
		got := call(t, s.Step, c.Config, nil)
		if listed {
			assertPortStep(t, exp.Steps[i], got)
			continue
		}
		assertPHP(t, s.PHP, got, s.Step)
	}
}

// assertPHP checks a case that is not a recorded difference: this port must
// give what PHP gave.
func assertPHP(t *testing.T, php phpResult, got outcome, in fixtureInput) {
	t.Helper()
	if !php.OK {
		if got.err == nil {
			t.Fatalf("PHP threw %s, this port gave %s", php.ErrorClass, got.describe())
		}
		// The error is the one the difference calls for: PHP's TypeError for
		// a missing group is an unknown group here, and its
		// InvalidEmailException is an invalid address.
		switch php.ErrorClass {
		case "TypeError":
			if !errors.Is(got.err, ErrUnknownGroup) {
				t.Fatalf("PHP threw TypeError for the group, this port returned %v, want ErrUnknownGroup", got.err)
			}
		case `Creativeorange\Gravatar\Exceptions\InvalidEmailException`:
			if !errors.Is(got.err, ErrInvalidEmail) {
				t.Fatalf("PHP rejected the address, this port returned %v, want ErrInvalidEmail", got.err)
			}
		default:
			t.Fatalf("PHP threw %s, which this runner does not know how to compare", php.ErrorClass)
		}
		return
	}
	if got.err != nil {
		t.Fatalf("PHP gave %s, this port returned %v", php.text(), got.err)
	}
	if in.Op == "exists" {
		t.Fatalf("an exists case that is not a recorded difference cannot be compared: PHP returns int|false and this port (bool, error); record it in differences.json")
	}
	if got.url != php.text() {
		t.Fatalf("url = %q\n   PHP %q", got.url, php.text())
	}
}

// assertPortStep checks a recorded difference: this port must give the
// recorded result exactly.
func assertPortStep(t *testing.T, exp portStepResult, got outcome) {
	t.Helper()
	switch {
	case exp.URL != nil:
		if got.err != nil || got.url != *exp.URL {
			t.Fatalf("url = %q, %v; want %q", got.url, got.err, *exp.URL)
		}
	case exp.Error != "":
		if word := errWord(got.err); word != exp.Error {
			t.Fatalf("error = %q (%v); want %q", word, got.err, exp.Error)
		}
	case exp.Exists != nil:
		if got.err != nil && !existsFailed(got.err) {
			t.Fatalf("Exists returned %v before sending a request", got.err)
		}
		if got.probe == nil {
			t.Fatalf("Exists sent no request (%v); want %s at %q", got.err, exp.Exists.Result, exp.Exists.URL)
		}
		if got.probe.URL != exp.Exists.URL || got.probe.Result != exp.Exists.Result {
			t.Fatalf("Exists = %s at %q; want %s at %q", got.probe.Result, got.probe.URL, exp.Exists.Result, exp.Exists.URL)
		}
	default:
		t.Fatalf("differences.json entry has no url, error, or exists value")
	}
}

// existsFailed reports whether err came from the HTTP exchange of Exists
// rather than from validating its input.
func existsFailed(err error) bool {
	return err != nil && !errors.Is(err, ErrInvalidEmail) && !errors.Is(err, ErrInvalidOption)
}

// errWord maps this port's error to the fixture vocabulary.
func errWord(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrInvalidEmail):
		return "invalid-email"
	case errors.Is(err, ErrUnknownGroup):
		return "unknown-group"
	case errors.Is(err, ErrInvalidFallback):
		return "invalid-fallback"
	case errors.Is(err, ErrInvalidRating):
		return "invalid-rating"
	case errors.Is(err, ErrInvalidSize):
		return "invalid-size"
	case errors.Is(err, ErrInvalidExtension):
		return "invalid-extension"
	case errors.Is(err, ErrInvalidGroupName):
		return "invalid-group-name"
	default:
		return "error"
	}
}

// outcome is what one call to this port produced.
type outcome struct {
	url   string
	err   error
	probe *probe // set by an exists call
}

type probe struct {
	URL    string // the URL this port requested
	Result string // "true", "false", or "error"
}

func (o outcome) describe() string {
	switch {
	case o.err != nil:
		return "error " + errWord(o.err)
	case o.probe != nil:
		return "exists " + o.probe.Result + " at " + o.probe.URL
	default:
		return o.url
	}
}

// call replays one call to the PHP package. base is the Gravatar a sequence
// carries from its previous step; nil starts from the case's configuration.
func call(t *testing.T, in fixtureInput, caseConfig json.RawMessage, base *Gravatar) outcome {
	t.Helper()
	email := in.Email
	if in.EmailHex != "" {
		b, err := hex.DecodeString(in.EmailHex)
		if err != nil {
			t.Fatalf("email_hex does not decode: %v", err)
		}
		email = string(b)
	}
	if in.Op == "exists" {
		return existsCall(t, in, email, caseConfig, base)
	}

	config, g, err := configured(in, caseConfig, base)
	if err != nil {
		return outcome{err: err}
	}
	// A group name selects a configuration group, merged over the default
	// group as PHP's setConfig() does. null and "default" select the default
	// group. PHP throws a TypeError for any other name that is not configured,
	// and this port returns ErrUnknownGroup.
	if in.Group != nil && *in.Group != "default" {
		// null selects the default group, as it does in PHP. Any other name
		// has to be a configured group, and "" is not one: PHP throws for it.
		// This is a lookup, as laravelgravatar.Group does it, not a
		// registration. A name that is not a configured group is unknown,
		// whatever its shape: a name with a space or a dot could not have
		// been registered with ValidGroupName, so no group answers to it.
		groupRaw, ok := config[*in.Group]
		if !ok {
			return outcome{err: unknownGroup(*in.Group)}
		}
		group, err := decodeGroup(groupRaw)
		if err != nil {
			return outcome{err: err}
		}
		if g, err = g.With(optionsFromPHP(group)...); err != nil {
			return outcome{err: err}
		}
	}
	// An inline array replaces each of the keys it names; the others keep the
	// group's values.
	overrides, err := decodeGroup(in.Inline)
	if err != nil {
		t.Fatalf("malformed inline overrides: %v", err)
	}
	if len(overrides) != 0 {
		if g, err = g.With(optionsFromPHP(overrides)...); err != nil {
			return outcome{err: err}
		}
	}
	// A fluent fallback() sets the fallback of the call that follows it.
	if in.Op == "fallback_get" {
		if g, err = g.With(Fallback(in.Fallback)); err != nil {
			return outcome{err: err}
		}
	}

	switch in.Op {
	case "get", "fallback_get":
		url, err := g.URL(email)
		return outcome{url: url, err: err}
	case "hash_only":
		// The fixture's hash_only op is PHP's private hashEmail(): it hashes
		// without validating. This port's Hash validates, which is a recorded
		// difference for an address PHP would reject.
		hash, err := g.Hash(email)
		return outcome{url: hash, err: err}
	default:
		t.Fatalf("unknown op %q", in.Op)
		return outcome{}
	}
}

// configured builds the Gravatar a call starts from: base when a sequence
// carries one, else the default group of the case's configuration over the
// shipped defaults. It also returns the configuration, each group as the
// JSON the fixture holds for it. replaceConfig models PHP replacing the whole
// default group by inserting clear options. Go callers request those clears
// explicitly with NoFallback, MaxRating(""), Extension("") and Size(0).
func configured(in fixtureInput, caseConfig json.RawMessage, base *Gravatar) (map[string]json.RawMessage, Gravatar, error) {
	raw := in.Config
	if len(raw) == 0 {
		raw = caseConfig
	}
	config := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &config); err != nil {
			return nil, Gravatar{}, err
		}
	}
	// The configuration is applied the way laravelgravatar.Register applies
	// it: every group name is checked when it is defined, and a name that
	// fails refuses the whole configuration before anything is looked up. So
	// a group called "small avatar" or "literal.dot" is never defined here,
	// although PHP can hold such a key.
	for name := range config {
		if name == "default" {
			continue // the built-in group, not a registered one
		}
		if err := ValidGroupName(name); err != nil {
			return nil, Gravatar{}, err
		}
	}
	if base != nil {
		return config, *base, nil
	}
	rawDefault, hasDefault := config["default"]
	if !hasDefault && !in.ReplaceConfig {
		return config, Gravatar{}, nil // the shipped defaults stand
	}
	def, err := decodeGroup(rawDefault)
	if err != nil {
		return nil, Gravatar{}, err
	}
	var opts []Option
	if in.ReplaceConfig {
		// The published default group is the whole group: a setting it
		// leaves out is absent, so that parameter is left out of the URL.
		opts = []Option{NoFallback(), MaxRating(""), Extension(""), Size(0), Secure(false), ForceDefault(false)}
	}
	// Otherwise the published settings replace the shipped ones key by key
	// and the rest of the shipped defaults stand, as mergeConfigFrom does.
	g, err := Gravatar{}.With(append(opts, optionsFromPHP(def)...)...)
	return config, g, err
}

// decodeGroup reads a PHP array. JSON objects carry named keys. JSON lists
// have only numeric keys, which no Gravatar setting reads.
func decodeGroup(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if !json.Valid(raw) {
		return nil, errors.New("invalid configuration JSON")
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	switch array := value.(type) {
	case map[string]any:
		return array, nil
	case []any:
		return nil, nil
	default:
		return nil, errors.New("configuration must be a PHP array")
	}
}

func unknownGroup(name string) error {
	return &unknownGroupError{name: name}
}

type unknownGroupError struct{ name string }

func (e *unknownGroupError) Error() string {
	return "gravatar: unknown config group " + strconv.Quote(e.name)
}

func (e *unknownGroupError) Is(target error) bool { return target == ErrUnknownGroup }

// optionsFromPHP maps the six keys of config/gravatar.php to this port's
// options with the value PHP's config file holds for each, under PHP's own
// rules for when a value reaches the URL:
//
//   - size: an integer is the size in pixels; any other value leaves s out;
//   - secure and forceDefault: only the boolean true turns them on;
//   - maximumRating, forceExtension, and fallback: a value PHP considers
//     false (null, false, 0, "", "0") leaves the parameter out; any other
//     value is passed on for this port to accept or reject.
//
// "0" is passed on too, although PHP leaves the parameter out for it, so the
// port rejects a value that only works by being false. Passing values on is
// what makes a recorded difference show: PHP sends "PG", ".png" or "bogus" to
// Gravatar, and this port rejects them. A key PHP does not know is ignored.
func optionsFromPHP(m map[string]any) []Option {
	opts := make([]Option, 0, 6)
	if v, ok := m["size"]; ok {
		opts = append(opts, Size(phpInt(v)))
	}
	if v, ok := m["secure"]; ok {
		opts = append(opts, Secure(v == true))
	}
	if v, ok := m["forceDefault"]; ok {
		opts = append(opts, ForceDefault(v == true))
	}
	if v, ok := m["maximumRating"]; ok {
		opts = append(opts, ratingFromPHP(v))
	}
	if v, ok := m["forceExtension"]; ok {
		opts = append(opts, extensionFromPHP(v))
	}
	if v, ok := m["fallback"]; ok {
		opts = append(opts, fallbackFromPHP(v))
	}
	return opts
}

// phpInt returns the integer v when it is one, else 0, which leaves s out.
func phpInt(v any) int {
	if n, ok := v.(json.Number); ok {
		if integer, err := strconv.Atoi(n.String()); err == nil {
			return integer
		}
	}
	return 0
}

// phpTruthy reports whether PHP considers v true in a boolean context.
func phpTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case json.Number:
		n, _ := x.Float64()
		return n != 0
	case []any:
		return len(x) != 0
	case map[string]any:
		return len(x) != 0
	case string:
		return x != "" && x != "0"
	default:
		return true
	}
}

// phpText is v as the text PHP would put in the URL: a string as it is, and
// any other value in its string form.
func phpText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return ""
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return strconv.FormatInt(n, 10)
		}
		n, _ := x.Float64()
		return strconv.FormatFloat(n, 'G', 14, 64)
	case []any, map[string]any:
		return "Array"
	default:
		return ""
	}
}

func ratingFromPHP(v any) Option {
	if !phpTruthy(v) && v != "0" {
		return MaxRating("")
	}
	return MaxRating(Rating(phpText(v)))
}

func extensionFromPHP(v any) Option {
	if !phpTruthy(v) && v != "0" {
		return Extension("")
	}
	return Extension(phpText(v))
}

func fallbackFromPHP(v any) Option {
	if !phpTruthy(v) && v != "0" {
		return NoFallback()
	}
	return Fallback(phpText(v))
}

// existsCall replays Gravatar::exists() against the response status lines the
// fixture recorded for it.
func existsCall(t *testing.T, in fixtureInput, email string, caseConfig json.RawMessage, base *Gravatar) outcome {
	t.Helper()
	_, g, err := configured(in, caseConfig, base)
	if err != nil {
		return outcome{err: err}
	}
	doer := &scriptedDoer{t: t}
	switch raw := string(in.Headers); raw {
	case "false", "null":
		doer.failed = true // @get_headers() returned false.
	default:
		if err := json.Unmarshal(in.Headers, &doer.statuses); err != nil {
			t.Fatalf("headers do not decode: %v", err)
		}
	}
	if g, err = g.With(HTTPClient(doer)); err != nil {
		t.Fatalf("HTTPClient: %v", err)
	}
	ok, err := g.Exists(context.Background(), email)
	if err != nil && !existsFailed(err) {
		return outcome{err: err} // rejected before any request
	}
	p := &probe{URL: doer.requestURL}
	switch {
	case err != nil:
		p.Result = "error"
	case ok:
		p.Result = "true"
	default:
		p.Result = "false"
	}
	return outcome{probe: p, err: err}
}

// scriptedDoer answers each request with the next status line PHP's
// get_headers() recorded for the case, and records the URL it was asked for.
type scriptedDoer struct {
	t          *testing.T
	statuses   []string
	failed     bool
	requestURL string
	calls      int
}

func (d *scriptedDoer) Do(req *http.Request) (*http.Response, error) {
	d.calls++
	d.requestURL = req.URL.String()
	if d.failed {
		return nil, errors.New("scripted network failure")
	}
	if req.Method != http.MethodHead {
		d.t.Errorf("Exists sent %s, want HEAD", req.Method)
	}
	line := d.statuses[min(d.calls-1, len(d.statuses)-1)]
	// "HTTP/1.1 200 OK": the status code follows the second space.
	_, rest, ok := strings.Cut(line, " ")
	if !ok {
		d.t.Fatalf("scripted status line %q has no status code", line)
	}
	code, _, _ := strings.Cut(rest, " ")
	status, err := strconv.Atoi(code)
	if err != nil {
		d.t.Fatalf("scripted status line %q does not decode: %v", line, err)
	}
	return &http.Response{
		StatusCode: status,
		Status:     line,
		Header:     make(http.Header),
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

func TestFixturePHPArrayAndNumberTypes(t *testing.T) {
	group, err := decodeGroup(json.RawMessage(`{"size":200.0,"integer":200,"numeric_string":"200","empty":[],"assoc":{"x":1},"list":[false]}`))
	if err != nil {
		t.Fatal(err)
	}
	if phpInt(group["size"]) != 0 || phpInt(group["integer"]) != 200 || phpInt(group["numeric_string"]) != 0 {
		t.Errorf("PHP integer conversion lost a value's type: %v", group)
	}
	if phpTruthy(group["empty"]) || !phpTruthy(group["assoc"]) || !phpTruthy(group["list"]) {
		t.Errorf("PHP array truthiness: %v", group)
	}
	if phpText(group["list"]) != "Array" || phpText(group["assoc"]) != "Array" {
		t.Errorf("PHP array string conversion: %v", group)
	}
	for _, raw := range []string{`{"size":`, `true`, `"bad"`, `{} {}`} {
		if _, err := decodeGroup(json.RawMessage(raw)); err == nil {
			t.Errorf("accepted a malformed group: %s", raw)
		}
	}
}

package internal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"
)

var ErrInvalidArtifact = errors.New("invalid artifact")

type Config struct {
	IntegrationSuiteTokenURL string     `yaml:"tokenURL"`
	IntegrationSuiteAPIURL   string     `yaml:"url"`
	Artifacts                []Artifact `yaml:"artifacts"`
}

// PurposeE2E marks an artifact that exists only for end-to-end tests, such as a mock.
const PurposeE2E = "e2e"

// End-to-end suites. SuiteMock holds the mocks (purpose: e2e) and the copies
// (e2e block); SuiteLive holds the originals of the entries with e2e_live.
const (
	SuiteMock = "mock"
	SuiteLive = "live"
)

// Suites lists the end-to-end suites in contract order.
var Suites = []string{SuiteMock, SuiteLive}

// ErrUnknownSuite is returned for a --suite value that is not a suite.
var ErrUnknownSuite = errors.New("unknown end-to-end suite")

// ParseSuites returns the suites selected by the --suite value: every suite
// when it is empty, otherwise that single suite.
func ParseSuites(value string) ([]string, error) {
	if value == "" {
		return append([]string{}, Suites...), nil
	}
	for _, s := range Suites {
		if value == s {
			return []string{s}, nil
		}
	}
	return nil, fmt.Errorf("%w %q, accepted values: %s", ErrUnknownSuite, value, strings.Join(Suites, ", "))
}

// Artifact is an Integration Suite iFlow stored in packages/<Package>/<ID>/.
// Package is the Integration Suite package ID. E2E, Purpose and E2ELive are
// only used by `inco e2e deploy`.
type Artifact struct {
	ID      string    `yaml:"id"`
	Package string    `yaml:"package"`
	Version string    `yaml:"version"`
	E2E     E2ECopies `yaml:"e2e"`
	Purpose string    `yaml:"purpose"`
	// E2ELive puts the original iFlow itself in the live suite.
	E2ELive bool `yaml:"e2e_live"`
}

// E2ECopy is a test copy of an artifact: deployed as ID in Package, in Suite
// (SuiteMock when empty), with the externalized Parameters set on it.
type E2ECopy struct {
	ID         string            `yaml:"id"`
	Package    string            `yaml:"package"`
	Suite      string            `yaml:"suite"`
	Parameters map[string]string `yaml:"parameters"`
	// malformed marks a copy read from a value that is not an object.
	malformed bool
}

// SuiteOrDefault is the suite of the copy, SuiteMock when Suite is empty.
func (c E2ECopy) SuiteOrDefault() string {
	if c.Suite == "" {
		return SuiteMock
	}
	return c.Suite
}

// E2ECopies are the test copies of an artifact. In inco.yaml, e2e is either
// one copy object or a list of copy objects. A value of another shape is kept
// as one malformed copy, so that the entry fails validation instead of the
// whole file failing to load.
type E2ECopies []E2ECopy

// UnmarshalYAML reads e2e from a list of copy objects or from one copy object.
func (c *E2ECopies) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var list []E2ECopy
	if err := unmarshal(&list); err == nil {
		if list == nil {
			list = []E2ECopy{}
		}
		*c = list
		return nil
	}
	var single E2ECopy
	if err := unmarshal(&single); err == nil {
		*c = E2ECopies{single}
		return nil
	}
	*c = E2ECopies{{malformed: true}}
	return nil
}

// ValidateE2E applies Validate, then the end-to-end rules on E2E, Purpose and E2ELive.
func (a Artifact) ValidateE2E() error {
	if err := a.Validate(); err != nil {
		return err
	}
	if a.Purpose != "" && a.Purpose != PurposeE2E {
		return fmt.Errorf("%w: purpose %q is not supported, only %q", ErrInvalidArtifact, a.Purpose, PurposeE2E)
	}
	if a.Purpose == PurposeE2E && a.E2ELive {
		return fmt.Errorf("%w: %s has both purpose %q and e2e_live, a mock is not tested live", ErrInvalidArtifact, a.ID, PurposeE2E)
	}
	if a.E2E == nil {
		return nil
	}
	if a.Purpose == PurposeE2E {
		return fmt.Errorf("%w: %s has both purpose %q and an e2e block", ErrInvalidArtifact, a.ID, PurposeE2E)
	}
	if len(a.E2E) == 0 {
		return fmt.Errorf("%w: %s has an empty e2e list", ErrInvalidArtifact, a.ID)
	}
	ids := map[string]bool{}
	suites := map[string]bool{}
	for _, c := range a.E2E {
		if err := a.validateCopy(c); err != nil {
			return err
		}
		if ids[c.ID] {
			return fmt.Errorf("%w: %s has two copies with id %q", ErrInvalidArtifact, a.ID, c.ID)
		}
		suite := c.SuiteOrDefault()
		if suites[suite] {
			return fmt.Errorf("%w: %s has two copies in suite %q, at most one per suite", ErrInvalidArtifact, a.ID, suite)
		}
		ids[c.ID], suites[suite] = true, true
	}
	if a.E2ELive && suites[SuiteLive] {
		return fmt.Errorf("%w: %s has both e2e_live and a copy in suite %q, the live suite tests either the original or a copy", ErrInvalidArtifact, a.ID, SuiteLive)
	}
	return nil
}

// validateCopy checks one copy of a against the per-copy rules.
func (a Artifact) validateCopy(c E2ECopy) error {
	if c.malformed {
		return fmt.Errorf("%w: e2e of %s must be an object or a list of objects", ErrInvalidArtifact, a.ID)
	}
	if c.ID == "" || c.Package == "" {
		return fmt.Errorf("%w: e2e.id and e2e.package are required (e2e.id=%q, e2e.package=%q)", ErrInvalidArtifact, c.ID, c.Package)
	}
	for _, field := range []struct{ name, value string }{{"e2e.id", c.ID}, {"e2e.package", c.Package}} {
		if strings.ContainsAny(field.value, `/\`) || strings.Contains(field.value, "..") {
			return fmt.Errorf("%w: %s %q must not contain '/', '\\' or '..'", ErrInvalidArtifact, field.name, field.value)
		}
	}
	if c.ID == a.ID {
		return fmt.Errorf("%w: e2e.id %q is the original's id, the copy would overwrite it", ErrInvalidArtifact, c.ID)
	}
	if c.Package == a.Package {
		return fmt.Errorf("%w: e2e.package %q is the original's package", ErrInvalidArtifact, c.Package)
	}
	if suite := c.SuiteOrDefault(); suite != SuiteMock && suite != SuiteLive {
		return fmt.Errorf("%w: e2e.suite %q of %s is not supported, only %s", ErrInvalidArtifact, c.Suite, c.ID, strings.Join(Suites, ", "))
	}
	return nil
}

// Validate checks required fields and that ID and Package are safe folder names.
func (a Artifact) Validate() error {
	if a.ID == "" || a.Package == "" || a.Version == "" {
		return fmt.Errorf("%w: id, package and version are required (id=%q, package=%q, version=%q)", ErrInvalidArtifact, a.ID, a.Package, a.Version)
	}
	for name, value := range map[string]string{"id": a.ID, "package": a.Package} {
		if strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") {
			return fmt.Errorf("%w: %s %q must not contain '/', '\\' or '..'", ErrInvalidArtifact, name, value)
		}
	}
	return nil
}

// obsoleteKeys are root keys of the manifest that inco no longer reads.
var obsoleteKeys = []string{"testPaths", "uploadScripts"}

// ObsoleteKeys returns the obsolete root keys present in the manifest data, in
// a fixed order. It returns nil when there are none or the data is not YAML.
func ObsoleteKeys(data []byte) []string {
	var root map[string]any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil
	}
	var found []string
	for _, key := range obsoleteKeys {
		if _, ok := root[key]; ok {
			found = append(found, key)
		}
	}
	return found
}

// ErrUnreadableManifest is returned when the manifest cannot be decoded: its
// YAML syntax is invalid or a value has the wrong type for its key.
var ErrUnreadableManifest = errors.New("inco.yaml cannot be read")

// LoadConfig decodes the manifest. Unknown keys are ignored. A syntax error or
// a value of the wrong type is an error that holds its line and column.
func LoadConfig(data []byte) (Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrUnreadableManifest, err)
	}
	return cfg, nil
}

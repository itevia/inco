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
	TestPaths                []string   `yaml:"testPaths"`
	UploadScripts            []Iflow    `yaml:"uploadScripts"`
	Artifacts                []Artifact `yaml:"artifacts"`
}

type Iflow struct {
	ID      string   `yaml:"id"`
	Version string   `yaml:"version"`
	Scripts []Script `yaml:"scripts"`
}

type Script struct {
	ID   string `yaml:"id"`
	Type string `yaml:"type"`
	Path string `yaml:"path"`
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
	ID      string         `yaml:"id"`
	Package string         `yaml:"package"`
	Version string         `yaml:"version"`
	E2E     *E2EDeployment `yaml:"e2e"`
	Purpose string         `yaml:"purpose"`
	// E2ELive puts the original iFlow itself in the live suite.
	E2ELive bool `yaml:"e2e_live"`
}

// E2EDeployment is the test copy of an artifact: deployed as ID in Package,
// with the externalized Parameters set on it.
type E2EDeployment struct {
	ID         string            `yaml:"id"`
	Package    string            `yaml:"package"`
	Parameters map[string]string `yaml:"parameters"`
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
	if a.E2E.ID == "" || a.E2E.Package == "" {
		return fmt.Errorf("%w: e2e.id and e2e.package are required (e2e.id=%q, e2e.package=%q)", ErrInvalidArtifact, a.E2E.ID, a.E2E.Package)
	}
	for _, field := range []struct{ name, value string }{{"e2e.id", a.E2E.ID}, {"e2e.package", a.E2E.Package}} {
		if strings.ContainsAny(field.value, `/\`) || strings.Contains(field.value, "..") {
			return fmt.Errorf("%w: %s %q must not contain '/', '\\' or '..'", ErrInvalidArtifact, field.name, field.value)
		}
	}
	if a.E2E.ID == a.ID {
		return fmt.Errorf("%w: e2e.id %q is the original's id, the copy would overwrite it", ErrInvalidArtifact, a.E2E.ID)
	}
	if a.E2E.Package == a.Package {
		return fmt.Errorf("%w: e2e.package %q is the original's package", ErrInvalidArtifact, a.E2E.Package)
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

func LoadConfig(data []byte) Config {
	var cfg Config
	yaml.Unmarshal(data, &cfg)
	return cfg
}

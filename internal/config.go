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

// Artifact is an Integration Suite iFlow to pull into packages/<Package>/<ID>/.
type Artifact struct {
	ID      string `yaml:"id"`
	Package string `yaml:"package"`
	Version string `yaml:"version"`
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

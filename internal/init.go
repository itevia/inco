package internal

import (
	"github.com/goccy/go-yaml"
)

// initEntry is one artifact written by `inco init`, in the order of its keys.
type initEntry struct {
	ID      string `yaml:"id"`
	Package string `yaml:"package"`
	Version string `yaml:"version"`
}

// ListPackageIflows authenticates and returns the iFlows of packageIDs, sorted
// by package then ID. Only the iflow type is requested.
func ListPackageIflows(client IInventoryClient, packageIDs []string) ([]PackageArtifact, error) {
	return ListInventoryArtifacts(client, packageIDs, []ArtifactType{ArtifactTypeIflow})
}

// RenderManifest returns the content of a new inco.yaml that declares iflows
// at version active, in the given order, and nothing else.
func RenderManifest(iflows []PackageArtifact) ([]byte, error) {
	entries := make([]initEntry, 0, len(iflows))
	for _, iflow := range iflows {
		entries = append(entries, initEntry{ID: iflow.ID, Package: iflow.PackageID, Version: activeVersion})
	}
	return yaml.MarshalWithOptions(struct {
		Artifacts []initEntry `yaml:"artifacts"`
	}{Artifacts: entries}, yaml.IndentSequence(true))
}

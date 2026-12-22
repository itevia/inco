package internal

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrSelection is returned when --artifacts or --packages name something that
// is not declared in the manifest.
var ErrSelection = errors.New("invalid selection")

// ParseSelectionValues reads the values of --artifacts or --packages:
// comma-separated, trimmed, without empty or repeated values.
func ParseSelectionValues(values []string) []string {
	return splitValues(values)
}

// SelectArtifacts returns the entries of artifacts whose ID is in ids or whose
// Package is in packages, in manifest order, each once. Every value that
// matches no entry is reported in a single error.
func SelectArtifacts(artifacts []Artifact, ids, packages []string) ([]Artifact, error) {
	var unknown []string
	for _, id := range ids {
		if !slices.ContainsFunc(artifacts, func(a Artifact) bool { return a.ID == id }) {
			unknown = append(unknown, fmt.Sprintf("artifact %q", id))
		}
	}
	for _, pkg := range packages {
		if !slices.ContainsFunc(artifacts, func(a Artifact) bool { return a.Package == pkg }) {
			unknown = append(unknown, fmt.Sprintf("package %q", pkg))
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("%w: not declared in the artifacts of the manifest: %s", ErrSelection, strings.Join(unknown, ", "))
	}

	selected := []Artifact{}
	for _, artifact := range artifacts {
		if slices.Contains(ids, artifact.ID) || slices.Contains(packages, artifact.Package) {
			selected = append(selected, artifact)
		}
	}
	return selected, nil
}

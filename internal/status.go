package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const activeVersion = "active"

// ErrStatusTarget is returned when the artifact to compare cannot be determined.
var ErrStatusTarget = errors.New("cannot determine what to compare")

// timestampedFiles are the names of the Java properties files the tenant
// writes again with a new timestamp comment, even when their values are the same.
var timestampedFiles = []string{"metainfo.prop", "parameters.prop"}

// timestampLine is the comment line written by java.util.Properties.store,
// such as "#Fri Dec 18 17:19:48 UTC 2026".
var timestampLine = regexp.MustCompile(`(?m)^#[A-Z][a-z]{2} [A-Z][a-z]{2} \d{2} \d{2}:\d{2}:\d{2} \S+ \d{4}\r?(\n|\z)`)

// StatusTarget is what `inco artifacts status` compares: the local folder Dir
// and the Version of the iFlow ID on the tenant.
type StatusTarget struct {
	ID      string
	Version string
	Dir     string
}

// ArtifactStatus is the result of a comparison. The file lists are sorted
// '/'-separated paths relative to the artifact folder.
type ArtifactStatus struct {
	Target            StatusTarget
	LocalFingerprint  string
	RemoteFingerprint string
	Modified          []string
	LocalOnly         []string
	RemoteOnly        []string
}

// Identical reports whether the local and remote contents are the same.
func (s ArtifactStatus) Identical() bool {
	return s.LocalFingerprint == s.RemoteFingerprint
}

// ResolveStatusTarget returns the target for id. path and version, when not
// empty, take precedence over the entry of artifacts with that ID. Without
// path, exactly one entry must have that ID. The version defaults to active.
func ResolveStatusTarget(artifacts []Artifact, rootDir, id, path, version string) (StatusTarget, error) {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return StatusTarget{}, fmt.Errorf("%w: id %q must not be empty nor contain '/', '\\' or '..'", ErrInvalidArtifact, id)
	}
	var entries []Artifact
	for _, artifact := range artifacts {
		if artifact.ID == id {
			entries = append(entries, artifact)
		}
	}
	if version == "" && len(entries) == 1 {
		version = entries[0].Version
	}
	if path != "" {
		if version == "" {
			version = activeVersion
		}
		return StatusTarget{ID: id, Version: version, Dir: path}, nil
	}

	switch len(entries) {
	case 0:
		return StatusTarget{}, fmt.Errorf("%w: %s is not declared in inco.yaml, give its local folder with --path", ErrStatusTarget, id)
	case 1:
	default:
		return StatusTarget{}, fmt.Errorf("%w: %s is declared %d times in inco.yaml, give its local folder with --path", ErrStatusTarget, id, len(entries))
	}
	entry := entries[0]
	entry.Version = version
	if err := entry.Validate(); err != nil {
		return StatusTarget{}, err
	}
	return StatusTarget{ID: id, Version: version, Dir: ArtifactDir(rootDir, entry)}, nil
}

// CompareArtifact compares the local folder of target with what a pull of the
// same version would write, leaving out the timestamps the tenant regenerates.
// It only reads, from the tenant and from the folder.
func CompareArtifact(client IArtifactDownloader, target StatusTarget) (ArtifactStatus, error) {
	local, err := hashLocalDir(target.Dir)
	if err != nil {
		return ArtifactStatus{}, err
	}
	if err := client.RequestToken(); err != nil {
		return ArtifactStatus{}, fmt.Errorf("RequestToken: %w", err)
	}
	data, err := client.DownloadArtifact(Artifact{ID: target.ID, Version: target.Version})
	if err != nil {
		return ArtifactStatus{}, fmt.Errorf("download of %s (%s): %w", target.ID, target.Version, err)
	}
	remote, err := hashArchive(data)
	if err != nil {
		return ArtifactStatus{}, fmt.Errorf("content of %s (%s): %w", target.ID, target.Version, err)
	}

	status := ArtifactStatus{
		Target:            target,
		LocalFingerprint:  fingerprintFiles(local),
		RemoteFingerprint: fingerprintFiles(remote),
	}
	for _, path := range slices.Sorted(maps.Keys(local)) {
		sum, ok := remote[path]
		switch {
		case !ok:
			status.LocalOnly = append(status.LocalOnly, path)
		case sum != local[path]:
			status.Modified = append(status.Modified, path)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(remote)) {
		if _, ok := local[path]; !ok {
			status.RemoteOnly = append(status.RemoteOnly, path)
		}
	}
	return status, nil
}

// hashComparable is hashFiles, except that the timestamp comment of the
// timestampedFiles is left out of their hash.
func hashComparable(dir string) (map[string]string, error) {
	hashes, err := hashFiles(dir)
	if err != nil {
		return nil, err
	}
	for rel := range hashes {
		if !slices.Contains(timestampedFiles, path.Base(rel)) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(timestampLine.ReplaceAll(data, nil))
		hashes[rel] = hex.EncodeToString(sum[:])
	}
	return hashes, nil
}

// hashLocalDir is hashComparable on an artifact folder, which may be a symbolic link.
func hashLocalDir(dir string) (map[string]string, error) {
	// WalkDir does not follow a root that is a symbolic link.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("artifact folder %s: %w", dir, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("artifact folder %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("artifact folder %s is not a directory", dir)
	}
	return hashComparable(resolved)
}

// hashArchive is hashComparable on the content of a zip archive, extracted like a
// pull does into a temporary folder.
func hashArchive(data []byte) (map[string]string, error) {
	tmp, err := os.MkdirTemp("", "inco-status-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "remote")
	if err := replaceWithArchive(data, dir); err != nil {
		return nil, err
	}
	return hashComparable(dir)
}

// RenderStatus prints the verdict, both fingerprints and the differing files.
func RenderStatus(status ArtifactStatus, w io.Writer) {
	verdict := "DIFFERENT"
	if status.Identical() {
		verdict = "IDENTICAL"
	}
	fmt.Fprintf(w, "%s %s (%s) %s\n", verdict, status.Target.ID, status.Target.Version, status.Target.Dir)
	fmt.Fprintf(w, "  local   %s\n", status.LocalFingerprint)
	fmt.Fprintf(w, "  remote  %s\n", status.RemoteFingerprint)
	for _, group := range []struct {
		label string
		paths []string
	}{
		{"modified", status.Modified},
		{"local only", status.LocalOnly},
		{"remote only", status.RemoteOnly},
	} {
		for _, path := range group.paths {
			fmt.Fprintf(w, "  %-11s  %s\n", group.label, path)
		}
	}
}

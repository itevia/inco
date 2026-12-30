package internal

import (
	"bytes"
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

// StatusTarget is what `inco artifacts status` and `inco artifacts diff` compare: the local folder Dir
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
	// LineEndingsOnly holds the modified files whose contents are the same
	// once every CRLF is replaced by LF.
	LineEndingsOnly map[string]bool
}

// lineEndingsOnly reports whether a and b differ only by CRLF versus LF.
func lineEndingsOnly(a, b []byte) bool {
	return !bytes.Equal(a, b) && bytes.Equal(bytes.ReplaceAll(a, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")))
}

// LineEndingNote is the note printed on stderr when n files differ only by
// line endings, or "" when n is 0.
func LineEndingNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("note: %d %s only by line endings: git may have converted them, see %s",
		n, pluralForm(n, "file differs", "files differ"), LineEndingsGuide)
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

// ArtifactContents holds both sides of a comparison: the content of each file,
// by '/'-separated path relative to the artifact folder, without the timestamps
// the tenant regenerates.
type ArtifactContents struct {
	Target StatusTarget
	Local  map[string][]byte
	Remote map[string][]byte
}

// LoadArtifact reads the local folder of target, then authenticates and reads
// the same version from the tenant. It only reads, on both sides.
func LoadArtifact(client IArtifactDownloader, target StatusTarget) (ArtifactContents, error) {
	local, err := readLocalContent(target.Dir)
	if err != nil {
		return ArtifactContents{}, err
	}
	if err := client.RequestToken(); err != nil {
		return ArtifactContents{}, fmt.Errorf("RequestToken: %w", err)
	}
	remote, err := downloadContent(client, target)
	if err != nil {
		return ArtifactContents{}, err
	}
	return ArtifactContents{Target: target, Local: local, Remote: remote}, nil
}

// Status compares both sides.
func (c ArtifactContents) Status() ArtifactStatus {
	status := ArtifactStatus{
		Target:            c.Target,
		LocalFingerprint:  fingerprintContent(c.Local),
		RemoteFingerprint: fingerprintContent(c.Remote),
	}
	for _, path := range slices.Sorted(maps.Keys(c.Local)) {
		remote, ok := c.Remote[path]
		switch {
		case !ok:
			status.LocalOnly = append(status.LocalOnly, path)
		case !bytes.Equal(remote, c.Local[path]):
			status.Modified = append(status.Modified, path)
			if lineEndingsOnly(remote, c.Local[path]) {
				if status.LineEndingsOnly == nil {
					status.LineEndingsOnly = map[string]bool{}
				}
				status.LineEndingsOnly[path] = true
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.Remote)) {
		if _, ok := c.Local[path]; !ok {
			status.RemoteOnly = append(status.RemoteOnly, path)
		}
	}
	return status
}

// fingerprintContent is fingerprintDir on files held in memory.
func fingerprintContent(files map[string][]byte) string {
	hashes := make(map[string]string, len(files))
	for path, data := range files {
		sum := sha256.Sum256(data)
		hashes[path] = hex.EncodeToString(sum[:])
	}
	return fingerprintFiles(hashes)
}

// readContent returns the content of the regular files under dir, leaving out
// the timestamp comment of the timestampedFiles.
func readContent(dir string) (map[string][]byte, error) {
	files, err := regularFiles(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	contents := make(map[string][]byte, len(files))
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		if slices.Contains(timestampedFiles, path.Base(rel)) {
			data = timestampLine.ReplaceAll(data, nil)
		}
		contents[rel] = data
	}
	return contents, nil
}

// readLocalContent is readContent on an artifact folder, which may be a symbolic link.
func readLocalContent(dir string) (map[string][]byte, error) {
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
	return readContent(resolved)
}

// downloadContent returns what a pull of target would write, read by
// readContent. The client must already have a token.
func downloadContent(client IArtifactDownloader, target StatusTarget) (map[string][]byte, error) {
	data, err := client.DownloadArtifact(Artifact{ID: target.ID, Version: target.Version})
	if err != nil {
		return nil, fmt.Errorf("download of %s (%s): %w", target.ID, target.Version, err)
	}
	contents, err := readArchive(data)
	if err != nil {
		return nil, fmt.Errorf("content of %s (%s): %w", target.ID, target.Version, err)
	}
	return contents, nil
}

// readArchive is readContent on a zip archive, extracted like a pull does into
// a temporary folder.
func readArchive(data []byte) (map[string][]byte, error) {
	tmp, err := os.MkdirTemp("", "inco-compare-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "remote")
	if err := replaceWithArchive(data, dir); err != nil {
		return nil, err
	}
	return readContent(dir)
}

// fileGroup is the files that differ in the same way.
type fileGroup struct {
	label string
	paths []string
}

// groups returns the differing files in output order.
func (s ArtifactStatus) groups() []fileGroup {
	return []fileGroup{
		{"modified", s.Modified},
		{"local only", s.LocalOnly},
		{"remote only", s.RemoteOnly},
	}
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
	for _, group := range status.groups() {
		for _, path := range group.paths {
			fmt.Fprintf(w, "  %-11s  %s%s\n", group.label, path, status.lineEndingSuffix(path))
		}
	}
}

func (s ArtifactStatus) lineEndingSuffix(path string) string {
	if s.LineEndingsOnly[path] {
		return " (line endings only)"
	}
	return ""
}

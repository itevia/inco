package internal

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const packagesDir = "packages"

var ErrUnsafeArchiveEntry = errors.New("unsafe archive entry")

// PullArtifacts authenticates over oauth2, then downloads each artifact and
// extracts it into rootDir/packages/<package>/<id>/.
func PullArtifacts(client IArtifactDownloader, rootDir string, artifacts []Artifact) error {
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}

	var pullErr error
	for _, artifact := range artifacts {
		if err := pullArtifact(client, rootDir, artifact); err != nil {
			fmt.Printf("FAILURE pulling %s, %v\n", artifact.ID, err)
			pullErr = fmt.Errorf("some artifacts failed to pull")
			continue
		}
		fmt.Printf("SUCCESS pulling %s (%s) into %s\n", artifact.ID, artifact.Version, ArtifactDir(rootDir, artifact))
	}
	return pullErr
}

// PullChangedArtifacts is PullArtifacts for a selection: each artifact is
// downloaded once and compared with its local folder, which is only replaced
// when both contents differ or the folder does not exist.
func PullChangedArtifacts(client IArtifactDownloader, rootDir string, artifacts []Artifact) error {
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}

	var pullErr error
	for _, artifact := range artifacts {
		dir := ArtifactDir(rootDir, artifact)
		changed, err := pullChangedArtifact(client, dir, artifact)
		switch {
		case err != nil:
			fmt.Printf("FAILURE pulling %s, %v\n", artifact.ID, err)
			pullErr = fmt.Errorf("some artifacts failed to pull")
		case !changed:
			fmt.Printf("UNCHANGED %s (%s) %s\n", artifact.ID, artifact.Version, dir)
		default:
			fmt.Printf("SUCCESS pulling %s (%s) into %s\n", artifact.ID, artifact.Version, dir)
		}
	}
	return pullErr
}

// pullChangedArtifact replaces dir with the tenant content of artifact unless
// both are identical. It reports whether dir was replaced.
func pullChangedArtifact(client IArtifactDownloader, dir string, artifact Artifact) (bool, error) {
	if err := artifact.Validate(); err != nil {
		return false, err
	}
	data, err := client.DownloadArtifact(artifact)
	if err != nil {
		return false, fmt.Errorf("download: %w", err)
	}
	remote, err := readArchive(data)
	if err != nil {
		return false, fmt.Errorf("content of %s (%s): %w", artifact.ID, artifact.Version, err)
	}
	local, err := readLocalContent(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return false, err
	case fingerprintContent(local) == fingerprintContent(remote):
		return false, nil
	}
	return true, writeArchive(data, dir)
}

// ArtifactDir returns the folder where the artifact content is stored.
func ArtifactDir(rootDir string, artifact Artifact) string {
	return filepath.Join(rootDir, packagesDir, artifact.Package, artifact.ID)
}

func pullArtifact(client IArtifactDownloader, rootDir string, artifact Artifact) error {
	if err := artifact.Validate(); err != nil {
		return err
	}
	data, err := client.DownloadArtifact(artifact)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	return writeArchive(data, ArtifactDir(rootDir, artifact))
}

// writeArchive refuses names that macOS and Windows would write as one file,
// then replaces dir with the archive.
func writeArchive(data []byte, dir string) error {
	if err := checkCaseCollisions(data); err != nil {
		return err
	}
	return replaceWithArchive(data, dir)
}

// checkCaseCollisions refuses an archive holding two paths that differ only
// by letter case, such as script/Mapping.groovy and script/mapping.groovy.
func checkCaseCollisions(data []byte) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid archive: %w", err)
	}
	seen := map[string]string{}
	for _, file := range reader.File {
		name := strings.TrimSuffix(strings.ReplaceAll(file.Name, `\`, "/"), "/")
		key := strings.ToLower(name)
		if other, ok := seen[key]; ok && other != name {
			first, second := min(other, name), max(other, name)
			return fmt.Errorf("the archive holds %s and %s, which differ only by case: macOS and Windows would write them as one file", first, second)
		}
		seen[key] = name
	}
	return nil
}

// replaceWithArchive validates every zip entry before touching the disk, then
// empties targetDir and extracts the archive into it.
func replaceWithArchive(data []byte, targetDir string) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid archive: %w", err)
	}
	targets := make([]string, len(reader.File))
	for i, file := range reader.File {
		target, err := safeJoin(targetDir, file.Name)
		if err != nil {
			return err
		}
		targets[i] = target
	}

	if err := os.RemoveAll(targetDir); err != nil {
		return fmt.Errorf("cleaning %s: %w", targetDir, err)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	for i, file := range reader.File {
		if err := extractFile(file, targets[i]); err != nil {
			return fmt.Errorf("extracting %s: %w", file.Name, err)
		}
	}
	return nil
}

// safeJoin joins name to dir and rejects absolute names or names escaping dir.
func safeJoin(dir, name string) (string, error) {
	normalized := strings.ReplaceAll(name, `\`, "/")
	if filepath.IsAbs(normalized) || strings.HasPrefix(normalized, "/") || filepath.VolumeName(normalized) != "" {
		return "", fmt.Errorf("%w: %q is absolute", ErrUnsafeArchiveEntry, name)
	}
	target := filepath.Join(dir, filepath.FromSlash(normalized))
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q escapes target folder", ErrUnsafeArchiveEntry, name)
	}
	return target, nil
}

func extractFile(file *zip.File, target string) error {
	if file.FileInfo().IsDir() {
		return os.MkdirAll(target, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

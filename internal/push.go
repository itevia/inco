package internal

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	manifestPath  = "META-INF/MANIFEST.MF"
	bundleNameKey = "Bundle-Name:"
)

// PushArtifacts authenticates over oauth2, fetches a CSRF token, then zips each
// artifact folder rootDir/packages/<package>/<id>/ and uploads it to the
// iFlow draft on the tenant.
func PushArtifacts(client IArtifactUploader, rootDir string, artifacts []Artifact) error {
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}
	if err := client.FetchCSRFToken(); err != nil {
		return fmt.Errorf("FetchCSRFToken: %w", err)
	}

	var pushErr error
	for _, artifact := range artifacts {
		if err := pushArtifact(client, rootDir, artifact); err != nil {
			fmt.Printf("FAILURE pushing %s, %v\n", artifact.ID, err)
			pushErr = fmt.Errorf("some artifacts failed to push")
			continue
		}
		fmt.Printf("SUCCESS pushing %s from %s\n", artifact.ID, ArtifactDir(rootDir, artifact))
	}
	return pushErr
}

func pushArtifact(client IArtifactUploader, rootDir string, artifact Artifact) error {
	if err := artifact.Validate(); err != nil {
		return err
	}
	dir := ArtifactDir(rootDir, artifact)
	content, err := zipDir(dir)
	if err != nil {
		return err
	}
	if err := client.UploadArtifact(artifact, artifactName(dir, artifact.ID), content); err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	return nil
}

// zipDir builds an in-memory zip archive of the regular files under dir.
// Entries are relative to dir, use '/' separators and are in lexical order.
func zipDir(dir string) ([]byte, error) {
	return zipDirWithOverrides(dir, nil)
}

// zipDirWithOverrides is zipDir, except that the files whose relative path is
// a key of overrides get the mapped content instead of their own.
func zipDirWithOverrides(dir string, overrides map[string][]byte) ([]byte, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("artifact folder %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("artifact folder %s is not a directory", dir)
	}

	buf := &bytes.Buffer{}
	writer := zip.NewWriter(buf)
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if content, ok := overrides[name]; ok {
			return addZipContent(writer, name, content)
		}
		return addZipFile(writer, path, name)
	})
	if err != nil {
		return nil, fmt.Errorf("zipping %s: %w", dir, err)
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func addZipFile(writer *zip.Writer, path, name string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}

func addZipContent(writer *zip.Writer, name string, content []byte) error {
	dst, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = dst.Write(content)
	return err
}

// artifactName returns the Bundle-Name declared in dir/META-INF/MANIFEST.MF,
// or fallback when the manifest or the key is missing.
func artifactName(dir, fallback string) string {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(manifestPath)))
	if err != nil {
		return fallback
	}
	if name := parseBundleName(data); name != "" {
		return name
	}
	return fallback
}

// parseBundleName reads Bundle-Name from a jar manifest, joining continuation
// lines (lines starting with a single space).
func parseBundleName(data []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	var value strings.Builder
	found := false
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if found {
			if !strings.HasPrefix(line, " ") {
				break
			}
			value.WriteString(line[1:])
			continue
		}
		if strings.HasPrefix(line, bundleNameKey) {
			found = true
			value.WriteString(strings.TrimPrefix(line, bundleNameKey))
		}
	}
	return strings.TrimSpace(value.String())
}

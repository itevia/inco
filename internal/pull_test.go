package internal

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	w := zip.NewWriter(buf)
	for name, content := range files {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

type downloaderMock struct {
	requestTokenError error
	contents          map[string][]byte
	errors            map[string]error
	downloaded        []string
}

func (d *downloaderMock) RequestToken() error { return d.requestTokenError }

func (d *downloaderMock) DownloadArtifact(a Artifact) ([]byte, error) {
	d.downloaded = append(d.downloaded, a.ID)
	if err := d.errors[a.ID]; err != nil {
		return nil, err
	}
	return d.contents[a.ID], nil
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestReplaceWithArchive(t *testing.T) {
	iflowZip := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}

	t.Run("Extract", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "packages", "pkg", "iflow")
		require.NoError(t, replaceWithArchive(buildZip(t, iflowZip), target))
		require.Equal(t, "Manifest-Version: 1.0", readFile(t, filepath.Join(target, "META-INF", "MANIFEST.MF")))
		require.Equal(t, "println 'hello'", readFile(t, filepath.Join(target, "src", "main", "resources", "script", "script1.groovy")))
	})

	t.Run("StaleFileRemoved", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "iflow")
		require.NoError(t, os.MkdirAll(target, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(target, "old.groovy"), []byte("old"), 0o644))
		require.NoError(t, replaceWithArchive(buildZip(t, iflowZip), target))
		require.NoFileExists(t, filepath.Join(target, "old.groovy"))
		require.FileExists(t, filepath.Join(target, "META-INF", "MANIFEST.MF"))
	})

	t.Run("EscapingEntryRejected", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "packages", "pkg", "iflow")
		require.NoError(t, os.MkdirAll(target, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644))
		err := replaceWithArchive(buildZip(t, map[string]string{"ok.txt": "ok", "../../evil.sh": "evil"}), target)
		require.ErrorIs(t, err, ErrUnsafeArchiveEntry)
		require.NoFileExists(t, filepath.Join(root, "packages", "evil.sh"))
		require.NoFileExists(t, filepath.Join(target, "ok.txt"))
		require.Equal(t, "keep", readFile(t, filepath.Join(target, "keep.txt")))
	})

	t.Run("AbsoluteEntryRejected", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "iflow")
		err := replaceWithArchive(buildZip(t, map[string]string{"/etc/evil": "evil"}), target)
		require.ErrorIs(t, err, ErrUnsafeArchiveEntry)
		require.NoDirExists(t, target)
	})

	t.Run("InvalidArchiveKeepsFolder", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "iflow")
		require.NoError(t, os.MkdirAll(target, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644))
		require.Error(t, replaceWithArchive([]byte("not a zip"), target))
		require.Equal(t, "keep", readFile(t, filepath.Join(target, "keep.txt")))
	})
}

func TestPullArtifacts(t *testing.T) {
	iflowZip := map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0"}

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &downloaderMock{requestTokenError: ErrUnexpectedStatusCode}
		root := t.TempDir()
		require.ErrorIs(t, PullArtifacts(client, root, []Artifact{{ID: "a", Package: "p", Version: "active"}}), ErrUnexpectedStatusCode)
		require.Empty(t, client.downloaded)
		require.NoDirExists(t, filepath.Join(root, packagesDir))
	})

	t.Run("OneFailingDoesNotBlockOthers", func(t *testing.T) {
		root := t.TempDir()
		client := &downloaderMock{
			contents: map[string][]byte{"second": buildZip(t, iflowZip)},
			errors:   map[string]error{"first": fmt.Errorf("%w: 404", ErrUnexpectedStatusCode)},
		}
		err := PullArtifacts(client, root, []Artifact{
			{ID: "first", Package: "pkg", Version: "active"},
			{ID: "second", Package: "pkg", Version: "1.0.3"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, []string{"first", "second"}, client.downloaded)
		require.NoDirExists(t, filepath.Join(root, packagesDir, "pkg", "first"))
		require.FileExists(t, filepath.Join(root, packagesDir, "pkg", "second", "META-INF", "MANIFEST.MF"))
	})

	t.Run("InvalidEntrySkipsDownload", func(t *testing.T) {
		root := t.TempDir()
		client := &downloaderMock{}
		err := PullArtifacts(client, root, []Artifact{{ID: "a", Package: "../outside", Version: "active"}})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Empty(t, client.downloaded)
	})

	t.Run("InvalidZipKeepsExistingFolder", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, packagesDir, "pkg", "a")
		require.NoError(t, os.MkdirAll(target, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644))
		client := &downloaderMock{contents: map[string][]byte{"a": []byte("garbage")}}
		require.Error(t, PullArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}))
		require.Equal(t, "keep", readFile(t, filepath.Join(target, "keep.txt")))
	})

	t.Run("AllSucceed", func(t *testing.T) {
		root := t.TempDir()
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, iflowZip), "b": buildZip(t, iflowZip)}}
		require.NoError(t, PullArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg1", Version: "active"},
			{ID: "b", Package: "pkg2", Version: "active"},
		}))
		require.FileExists(t, filepath.Join(root, packagesDir, "pkg1", "a", "META-INF", "MANIFEST.MF"))
		require.FileExists(t, filepath.Join(root, packagesDir, "pkg2", "b", "META-INF", "MANIFEST.MF"))
	})
}

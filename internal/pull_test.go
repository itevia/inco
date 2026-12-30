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
	versions          []string
}

func (d *downloaderMock) RequestToken() error { return d.requestTokenError }

func (d *downloaderMock) DownloadArtifact(a Artifact) ([]byte, error) {
	d.downloaded = append(d.downloaded, a.ID)
	d.versions = append(d.versions, a.Version)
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

func TestPullChangedArtifacts(t *testing.T) {
	tenant := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Mon Dec 21 09:05:01 CET 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	local := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Fri Dec 18 17:19:48 UTC 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	params := filepath.Join("src", "main", "resources", "parameters.prop")
	script := filepath.Join("src", "main", "resources", "script", "script1.groovy")

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &downloaderMock{requestTokenError: ErrUnexpectedStatusCode}
		require.ErrorIs(t, PullChangedArtifacts(client, t.TempDir(), []Artifact{{ID: "a", Package: "p", Version: "active"}}), ErrUnexpectedStatusCode)
		require.Empty(t, client.downloaded)
	})

	t.Run("IdenticalExceptTimestampLeavesFolderUntouched", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, packagesDir, "pkg", "a")
		writeFiles(t, dir, local)
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, tenant)}}
		require.NoError(t, PullChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}))
		require.Equal(t, []string{"a"}, client.downloaded)
		require.Equal(t, local["src/main/resources/parameters.prop"], readFile(t, filepath.Join(dir, params)))
	})

	t.Run("DifferentReplacesFolder", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, packagesDir, "pkg", "a")
		writeFiles(t, dir, local)
		writeFiles(t, dir, map[string]string{"src/main/resources/script/script1.groovy": "println 'edited'", "stale.txt": "x"})
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, tenant)}}
		require.NoError(t, PullChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}))
		require.Equal(t, "println 'hello'", readFile(t, filepath.Join(dir, script)))
		require.NoFileExists(t, filepath.Join(dir, "stale.txt"))
		require.Equal(t, tenant["src/main/resources/parameters.prop"], readFile(t, filepath.Join(dir, params)))
	})

	t.Run("MissingFolderIsPulled", func(t *testing.T) {
		root := t.TempDir()
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, tenant)}}
		require.NoError(t, PullChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}))
		require.Equal(t, "println 'hello'", readFile(t, filepath.Join(root, packagesDir, "pkg", "a", script)))
	})

	t.Run("UnreadableFolderFails", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, packagesDir, "pkg", "a")
		writeFiles(t, filepath.Dir(path), map[string]string{"a": "not a folder"})
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, tenant)}}
		require.ErrorContains(t, PullChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}), "some artifacts failed")
		require.Equal(t, "not a folder", readFile(t, path))
	})

	t.Run("PinnedVersionIsDownloaded", func(t *testing.T) {
		client := &downloaderMock{contents: map[string][]byte{"a": buildZip(t, tenant)}}
		require.NoError(t, PullChangedArtifacts(client, t.TempDir(), []Artifact{{ID: "a", Package: "pkg", Version: "1.0.3"}}))
		require.Equal(t, []string{"1.0.3"}, client.versions)
	})

	t.Run("FailureDoesNotStopOthersAndKeepsFolder", func(t *testing.T) {
		root := t.TempDir()
		first := filepath.Join(root, packagesDir, "pkg", "first")
		writeFiles(t, first, map[string]string{"keep.txt": "keep"})
		client := &downloaderMock{
			contents: map[string][]byte{"second": buildZip(t, tenant)},
			errors:   map[string]error{"first": fmt.Errorf("%w: 404", ErrUnexpectedStatusCode)},
		}
		err := PullChangedArtifacts(client, root, []Artifact{
			{ID: "first", Package: "pkg", Version: "active"},
			{ID: "second", Package: "pkg", Version: "active"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, "keep", readFile(t, filepath.Join(first, "keep.txt")))
		require.FileExists(t, filepath.Join(root, packagesDir, "pkg", "second", script))
	})

	t.Run("InvalidEntrySkipsDownload", func(t *testing.T) {
		client := &downloaderMock{}
		require.Error(t, PullChangedArtifacts(client, t.TempDir(), []Artifact{{ID: "a", Package: "../outside", Version: "active"}}))
		require.Empty(t, client.downloaded)
	})
}

func TestPullRefusesCaseCollisions(t *testing.T) {
	archive := buildZip(t, map[string]string{
		"src/main/resources/script/Mapping.groovy": "A",
		"src/main/resources/script/mapping.groovy": "B",
	})
	root := t.TempDir()
	dir := filepath.Join(root, packagesDir, "pkg", "X")
	writeFiles(t, dir, map[string]string{"keep.txt": "local"})
	client := &downloaderMock{contents: map[string][]byte{"X": archive}}
	artifacts := []Artifact{{ID: "X", Package: "pkg", Version: "active"}}

	err := PullArtifacts(client, root, artifacts)
	require.Error(t, err)
	require.Equal(t, "local", readFile(t, filepath.Join(dir, "keep.txt")), "the local folder is unchanged")

	err = PullChangedArtifacts(client, root, artifacts)
	require.Error(t, err)
	require.Equal(t, "local", readFile(t, filepath.Join(dir, "keep.txt")))

	// The names are given in the same order, whatever the order of the archive.
	for _, names := range [][]string{{"a/Mapping.groovy", "a/mapping.groovy"}, {"a/mapping.groovy", "a/Mapping.groovy"}} {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for _, name := range names {
			_, err := w.Create(name)
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		require.EqualError(t, checkCaseCollisions(buf.Bytes()),
			"the archive holds a/Mapping.groovy and a/mapping.groovy, which differ only by case: macOS and Windows would write them as one file")
	}

	// The comparison still works on such an archive.
	contents, err := LoadArtifact(client, StatusTarget{ID: "X", Version: "active", Dir: dir})
	require.NoError(t, err)
	require.False(t, contents.Status().Identical())
}

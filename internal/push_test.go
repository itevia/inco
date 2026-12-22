package internal

import (
	"archive/zip"
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func zipNames(t *testing.T, data []byte) []string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	names := make([]string, len(reader.File))
	for i, f := range reader.File {
		names[i] = f.Name
	}
	return names
}

type uploaderMock struct {
	requestTokenError error
	csrfError         error
	errors            map[string]error
	names             map[string]string
	contents          map[string][]byte
}

func (u *uploaderMock) RequestToken() error   { return u.requestTokenError }
func (u *uploaderMock) FetchCSRFToken() error { return u.csrfError }

func (u *uploaderMock) UploadArtifact(a Artifact, name string, content []byte) error {
	if u.names == nil {
		u.names = map[string]string{}
		u.contents = map[string][]byte{}
	}
	u.names[a.ID] = name
	u.contents[a.ID] = content
	return u.errors[a.ID]
}

func TestZipDir(t *testing.T) {
	files := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/script/script1.groovy": "println 'hello'",
		"b.txt": "b",
	}

	t.Run("RoundTrip", func(t *testing.T) {
		src := t.TempDir()
		writeFiles(t, src, files)
		data, err := zipDir(src)
		require.NoError(t, err)
		target := filepath.Join(t.TempDir(), "out")
		require.NoError(t, replaceWithArchive(data, target))
		for name, content := range files {
			require.Equal(t, content, readFile(t, filepath.Join(target, filepath.FromSlash(name))))
		}
	})

	t.Run("SlashSeparatorsAndLexicalOrder", func(t *testing.T) {
		src := t.TempDir()
		writeFiles(t, src, files)
		data, err := zipDir(src)
		require.NoError(t, err)
		require.Equal(t, []string{
			"META-INF/MANIFEST.MF",
			"b.txt",
			"src/main/resources/script/script1.groovy",
		}, zipNames(t, data))
	})

	t.Run("MissingDir", func(t *testing.T) {
		_, err := zipDir(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func TestArtifactName(t *testing.T) {
	tests := []struct {
		name     string
		manifest *string
		expected string
	}{
		{"Simple", ptr("Manifest-Version: 1.0\r\nBundle-Name: My iFlow\r\nBundle-Version: 1.0.0\r\n"), "My iFlow"},
		{"Wrapped", ptr("Manifest-Version: 1.0\nBundle-Name: A very long iFlow name that is wr\n apped over lines\nBundle-Version: 1.0.0\n"), "A very long iFlow name that is wrapped over lines"},
		{"MissingManifest", nil, "fallback"},
		{"MissingKey", ptr("Manifest-Version: 1.0\nBundle-SymbolicName: x\n"), "fallback"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.manifest != nil {
				writeFiles(t, dir, map[string]string{manifestPath: *tt.manifest})
			}
			require.Equal(t, tt.expected, artifactName(dir, "fallback"))
		})
	}
}

func ptr(s string) *string { return &s }

func TestPushArtifacts(t *testing.T) {
	first := Artifact{ID: "first", Package: "pkg", Version: "1.0.3"}
	second := Artifact{ID: "second", Package: "pkg", Version: "active"}
	setup := func(t *testing.T, artifacts ...Artifact) string {
		root := t.TempDir()
		for _, a := range artifacts {
			writeFiles(t, ArtifactDir(root, a), map[string]string{
				manifestPath:    "Bundle-Name: " + a.ID + " name\n",
				"script.groovy": "println '" + a.ID + "'",
			})
		}
		return root
	}

	t.Run("TokenFailure", func(t *testing.T) {
		mock := &uploaderMock{requestTokenError: fmt.Errorf("bad credentials")}
		require.ErrorContains(t, PushArtifacts(mock, setup(t, first), []Artifact{first}), "bad credentials")
		require.Empty(t, mock.names)
	})

	t.Run("CSRFFailure", func(t *testing.T) {
		mock := &uploaderMock{csrfError: fmt.Errorf("no csrf")}
		require.ErrorContains(t, PushArtifacts(mock, setup(t, first), []Artifact{first}), "no csrf")
		require.Empty(t, mock.names)
	})

	t.Run("InvalidEntryContinues", func(t *testing.T) {
		invalid := Artifact{ID: "bad", Package: "../outside", Version: "active"}
		root := setup(t, second)
		mock := &uploaderMock{}
		require.Error(t, PushArtifacts(mock, root, []Artifact{invalid, second}))
		require.NotContains(t, mock.names, "bad")
		require.Contains(t, mock.names, "second")
	})

	t.Run("MissingFolderContinues", func(t *testing.T) {
		root := setup(t, second)
		mock := &uploaderMock{}
		require.Error(t, PushArtifacts(mock, root, []Artifact{first, second}))
		require.NotContains(t, mock.names, "first")
		require.Contains(t, mock.names, "second")
	})

	t.Run("UploadError", func(t *testing.T) {
		mock := &uploaderMock{errors: map[string]error{"first": fmt.Errorf("locked")}}
		require.ErrorContains(t, PushArtifacts(mock, setup(t, first, second), []Artifact{first, second}), "some artifacts failed")
		require.Contains(t, mock.names, "second")
	})

	t.Run("AllSuccess", func(t *testing.T) {
		mock := &uploaderMock{}
		require.NoError(t, PushArtifacts(mock, setup(t, first, second), []Artifact{first, second}))
		require.Equal(t, map[string]string{"first": "first name", "second": "second name"}, mock.names)
		for _, id := range []string{"first", "second"} {
			target := filepath.Join(t.TempDir(), id)
			require.NoError(t, replaceWithArchive(mock.contents[id], target))
			require.Equal(t, "println '"+id+"'", readFile(t, filepath.Join(target, "script.groovy")))
		}
	})
}

// syncerMock serves drafts like downloaderMock and records uploads like
// uploaderMock. It also counts the CSRF token requests.
type syncerMock struct {
	downloaderMock
	upload    uploaderMock
	csrfCalls int
}

func (s *syncerMock) FetchCSRFToken() error {
	s.csrfCalls++
	return s.upload.csrfError
}

func (s *syncerMock) UploadArtifact(a Artifact, name string, content []byte) error {
	return s.upload.UploadArtifact(a, name, content)
}

func TestPushChangedArtifacts(t *testing.T) {
	draft := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Mon Dec 21 09:05:01 CET 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	local := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Fri Dec 18 17:19:48 UTC 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	edited := map[string]string{"src/main/resources/script/script1.groovy": "println 'edited'"}
	setup := func(t *testing.T, ids map[string]map[string]string) (string, *syncerMock) {
		t.Helper()
		root := t.TempDir()
		client := &syncerMock{downloaderMock: downloaderMock{contents: map[string][]byte{}}}
		for id, overrides := range ids {
			dir := filepath.Join(root, packagesDir, "pkg", id)
			writeFiles(t, dir, local)
			writeFiles(t, dir, overrides)
			client.contents[id] = buildZip(t, draft)
		}
		return root, client
	}

	t.Run("FailingRequestToken", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": edited})
		client.requestTokenError = ErrUnexpectedStatusCode
		require.ErrorIs(t, PushChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}}), ErrUnexpectedStatusCode)
		require.Empty(t, client.downloaded)
		require.Zero(t, client.csrfCalls)
		require.Empty(t, client.upload.names)
	})

	t.Run("AllIdenticalSendsNothing", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": nil, "b": nil})
		require.NoError(t, PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		}))
		require.Equal(t, []string{"a", "b"}, client.downloaded)
		require.Zero(t, client.csrfCalls)
		require.Empty(t, client.upload.names)
	})

	t.Run("OnlyDifferingIsSent", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": nil, "b": edited})
		require.NoError(t, PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		}))
		require.Equal(t, 1, client.csrfCalls)
		require.Equal(t, []string{"b"}, keys(client.upload.names))
		require.Contains(t, zipNames(t, client.upload.contents["b"]), "src/main/resources/script/script1.groovy")
	})

	t.Run("PinnedVersionComparesWithDraft", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": edited})
		require.NoError(t, PushChangedArtifacts(client, root, []Artifact{{ID: "a", Package: "pkg", Version: "1.0.3"}}))
		require.Equal(t, []string{activeVersion}, client.versions)
		require.Equal(t, []string{"a"}, keys(client.upload.names))
	})

	t.Run("MissingFolderFails", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"b": edited})
		err := PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, []string{"b"}, client.downloaded)
		require.Equal(t, []string{"b"}, keys(client.upload.names))
	})

	t.Run("DraftDownloadFailureSendsNothing", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": edited, "b": edited})
		client.errors = map[string]error{"a": fmt.Errorf("%w: 404", ErrUnexpectedStatusCode)}
		err := PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, []string{"b"}, keys(client.upload.names))
	})

	t.Run("CSRFFailureFailsQueued", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": nil, "b": edited})
		client.upload.csrfError = ErrUnexpectedStatusCode
		err := PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, 1, client.csrfCalls)
		require.Empty(t, client.upload.names)
	})

	t.Run("UploadFailureDoesNotStopOthers", func(t *testing.T) {
		root, client := setup(t, map[string]map[string]string{"a": edited, "b": edited})
		client.upload.errors = map[string]error{"a": ErrUnexpectedStatusCode}
		err := PushChangedArtifacts(client, root, []Artifact{
			{ID: "a", Package: "pkg", Version: "active"},
			{ID: "b", Package: "pkg", Version: "active"},
		})
		require.ErrorContains(t, err, "some artifacts failed")
		require.Equal(t, []string{"a", "b"}, keys(client.upload.names))
	})

	t.Run("InvalidEntrySkipsDownload", func(t *testing.T) {
		client := &syncerMock{}
		require.Error(t, PushChangedArtifacts(client, t.TempDir(), []Artifact{{ID: "a", Package: "../outside", Version: "active"}}))
		require.Empty(t, client.downloaded)
		require.Zero(t, client.csrfCalls)
	})
}

func keys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}

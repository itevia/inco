package internal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveStatusTarget(t *testing.T) {
	declared := []Artifact{
		{ID: "MyIflow", Package: "MyPackage", Version: "1.0.3"},
		{ID: "Twice", Package: "A", Version: "1.0.0"},
		{ID: "Twice", Package: "B", Version: "2.0.0"},
		{ID: "NoVersion", Package: "MyPackage"},
		{ID: "BadPackage", Package: "../outside", Version: "active"},
	}
	declaredDir := filepath.Join("root", "packages", "MyPackage", "MyIflow")

	for name, tc := range map[string]struct {
		artifacts         []Artifact
		id, path, version string
		expected          StatusTarget
		err               error
		message           string
	}{
		"declared":                  {artifacts: declared, id: "MyIflow", expected: StatusTarget{"MyIflow", "1.0.3", declaredDir}},
		"declared, version flag":    {artifacts: declared, id: "MyIflow", version: "active", expected: StatusTarget{"MyIflow", "active", declaredDir}},
		"declared, path flag":       {artifacts: declared, id: "MyIflow", path: "other", expected: StatusTarget{"MyIflow", "1.0.3", "other"}},
		"no manifest, path":         {id: "MyIflow", path: "other", expected: StatusTarget{"MyIflow", "active", "other"}},
		"no manifest, both flags":   {id: "MyIflow", path: "other", version: "1.0.1", expected: StatusTarget{"MyIflow", "1.0.1", "other"}},
		"no manifest, no path":      {id: "MyIflow", err: ErrStatusTarget, message: "--path"},
		"not declared":              {artifacts: declared, id: "Other", err: ErrStatusTarget, message: "--path"},
		"declared twice":            {artifacts: declared, id: "Twice", err: ErrStatusTarget, message: "--path"},
		"declared twice, path flag": {artifacts: declared, id: "Twice", path: "other", expected: StatusTarget{"Twice", "active", "other"}},
		"entry without version":     {artifacts: declared, id: "NoVersion", err: ErrInvalidArtifact},
		"entry with unsafe package": {artifacts: declared, id: "BadPackage", err: ErrInvalidArtifact},
		"empty id":                  {id: "", path: "other", err: ErrInvalidArtifact},
		"id with slash":             {id: "a/b", path: "other", err: ErrInvalidArtifact},
		"id with backslash":         {id: `a\b`, path: "other", err: ErrInvalidArtifact},
		"id with dots":              {id: "..", path: "other", err: ErrInvalidArtifact},
	} {
		t.Run(name, func(t *testing.T) {
			target, err := ResolveStatusTarget(tc.artifacts, "root", tc.id, tc.path, tc.version)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.ErrorContains(t, err, tc.message)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.expected, target)
		})
	}
}

func compareArtifact(client IArtifactDownloader, target StatusTarget) (ArtifactStatus, error) {
	contents, err := LoadArtifact(client, target)
	if err != nil {
		return ArtifactStatus{}, err
	}
	return contents.Status(), nil
}

func TestDownloadContentSharesToken(t *testing.T) {
	// A second token request would fail: downloadContent must not send any.
	client := &downloaderMock{requestTokenError: errors.New("token requested"), contents: map[string][]byte{
		"A": buildZip(t, map[string]string{"a.txt": "a"}),
		"B": buildZip(t, map[string]string{"b.txt": "b"}),
	}}
	for id, expected := range map[string]map[string][]byte{"A": {"a.txt": []byte("a")}, "B": {"b.txt": []byte("b")}} {
		contents, err := downloadContent(client, StatusTarget{ID: id, Version: "active"})
		require.NoError(t, err)
		require.Equal(t, expected, contents)
	}
}

func TestCompareArtifact(t *testing.T) {
	files := map[string]string{
		"META-INF/MANIFEST.MF":               "Manifest-Version: 1.0\n",
		"src/main/resources/script/a.groovy": "a\n",
		"src/main/resources/script/b.groovy": "b\n",
	}
	setup := func(t *testing.T, remote []byte) (StatusTarget, *downloaderMock) {
		dir := filepath.Join(t.TempDir(), "MyIflow")
		writeFiles(t, dir, files)
		return StatusTarget{ID: "MyIflow", Version: "active", Dir: dir}, &downloaderMock{contents: map[string][]byte{"MyIflow": remote}}
	}

	t.Run("identical", func(t *testing.T) {
		// buildZip writes the entries in the random order of the map.
		target, client := setup(t, buildZip(t, files))
		status, err := compareArtifact(client, target)
		require.NoError(t, err)
		require.True(t, status.Identical())
		expected, err := fingerprintDir(target.Dir)
		require.NoError(t, err)
		require.Equal(t, ArtifactStatus{Target: target, LocalFingerprint: expected, RemoteFingerprint: expected}, status)
	})

	t.Run("different, local folder kept", func(t *testing.T) {
		target, client := setup(t, buildZip(t, map[string]string{
			"META-INF/MANIFEST.MF":               "Manifest-Version: 1.0\r\n",
			"src/main/resources/script/a.groovy": "a\n",
			"src/main/resources/script/c.groovy": "c\n",
		}))
		before, err := hashFiles(target.Dir)
		require.NoError(t, err)
		status, err := compareArtifact(client, target)
		require.NoError(t, err)
		require.False(t, status.Identical())
		require.Equal(t, []string{"META-INF/MANIFEST.MF"}, status.Modified)
		require.Equal(t, []string{"src/main/resources/script/b.groovy"}, status.LocalOnly)
		require.Equal(t, []string{"src/main/resources/script/c.groovy"}, status.RemoteOnly)
		after, err := hashFiles(target.Dir)
		require.NoError(t, err)
		require.Equal(t, before, after)
	})

	t.Run("regenerated timestamps", func(t *testing.T) {
		const params = "src/main/resources/parameters.prop"
		const local = "#Fri Dec 18 17:19:48 UTC 2026\n#a note\nkey=value\n"
		for name, tc := range map[string]struct {
			file, local, remote string
			identical           bool
		}{
			"parameters.prop":       {params, local, "#Mon Dec 21 09:05:01 CET 2026\n#a note\nkey=value\n", true},
			"metainfo.prop":         {"metainfo.prop", local, "#Mon Dec 21 09:05:01 GMT+01:00 2026\n#a note\nkey=value\n", true},
			"CRLF":                  {params, "#Fri Dec 18 17:19:48 UTC 2026\r\nk=v\r\n", "#Mon Dec 21 09:05:01 UTC 2026\r\nk=v\r\n", true},
			"only the timestamp":    {params, "#Fri Dec 18 17:19:48 UTC 2026", "#Mon Dec 21 09:05:01 UTC 2026\n", true},
			"value changed":         {params, local, "#Fri Dec 18 17:19:48 UTC 2026\n#a note\nkey=other\n", false},
			"other comment changed": {params, local, "#Fri Dec 18 17:19:48 UTC 2026\n#other note\nkey=value\n", false},
			"other file":            {"other.prop", local, "#Mon Dec 21 09:05:01 UTC 2026\n#a note\nkey=value\n", false},
		} {
			t.Run(name, func(t *testing.T) {
				target, client := setup(t, nil)
				require.NoError(t, os.RemoveAll(target.Dir))
				writeFiles(t, target.Dir, map[string]string{tc.file: tc.local})
				client.contents["MyIflow"] = buildZip(t, map[string]string{tc.file: tc.remote})
				status, err := compareArtifact(client, target)
				require.NoError(t, err)
				require.Equal(t, tc.identical, status.Identical())
				if tc.identical {
					require.Empty(t, status.Modified)
				} else {
					require.Equal(t, []string{tc.file}, status.Modified)
				}
			})
		}
	})

	t.Run("symbolic link", func(t *testing.T) {
		target, client := setup(t, buildZip(t, files))
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target.Dir, link); err != nil && runtime.GOOS == "windows" {
			t.Skip("creating a symbolic link needs the developer mode or administrator rights on Windows")
		} else {
			require.NoError(t, err)
		}
		target.Dir = link
		status, err := compareArtifact(client, target)
		require.NoError(t, err)
		require.True(t, status.Identical())
	})

	t.Run("local folder errors come before the tenant", func(t *testing.T) {
		target, client := setup(t, nil)
		client.requestTokenError = errors.New("tenant contacted")
		dir := target.Dir

		target.Dir = filepath.Join(dir, "missing")
		_, err := compareArtifact(client, target)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.ErrorContains(t, err, target.Dir)

		target.Dir = filepath.Join(dir, "META-INF", "MANIFEST.MF")
		_, err = compareArtifact(client, target)
		require.ErrorContains(t, err, "not a directory")
	})

	t.Run("token failure", func(t *testing.T) {
		target, client := setup(t, nil)
		client.requestTokenError = ErrUnexpectedStatusCode
		_, err := compareArtifact(client, target)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Empty(t, client.downloaded)
	})

	t.Run("download failure", func(t *testing.T) {
		target, client := setup(t, nil)
		client.errors = map[string]error{"MyIflow": ErrUnexpectedStatusCode}
		_, err := compareArtifact(client, target)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.ErrorContains(t, err, "MyIflow")
	})

	t.Run("invalid archive", func(t *testing.T) {
		target, client := setup(t, []byte("not a zip"))
		_, err := compareArtifact(client, target)
		require.ErrorContains(t, err, "invalid archive")
	})

	t.Run("unsafe archive", func(t *testing.T) {
		target, client := setup(t, buildZip(t, map[string]string{"../evil.sh": "x"}))
		_, err := compareArtifact(client, target)
		require.ErrorIs(t, err, ErrUnsafeArchiveEntry)
	})
}

func TestRenderStatus(t *testing.T) {
	target := StatusTarget{ID: "MyIflow", Version: "active", Dir: "packages/MyPackage/MyIflow"}

	var out bytes.Buffer
	RenderStatus(ArtifactStatus{Target: target, LocalFingerprint: "aa", RemoteFingerprint: "aa"}, &out)
	require.Equal(t, `IDENTICAL MyIflow (active) packages/MyPackage/MyIflow
  local   aa
  remote  aa
`, out.String())

	out.Reset()
	RenderStatus(ArtifactStatus{
		Target: target, LocalFingerprint: "aa", RemoteFingerprint: "bb",
		Modified: []string{"a.groovy", "d.groovy"}, LocalOnly: []string{"b.groovy"}, RemoteOnly: []string{"c.groovy"},
	}, &out)
	require.Equal(t, `DIFFERENT MyIflow (active) packages/MyPackage/MyIflow
  local   aa
  remote  bb
  modified     a.groovy
  modified     d.groovy
  local only   b.groovy
  remote only  c.groovy
`, out.String())
}

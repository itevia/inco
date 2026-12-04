package internal

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func zipContents(t *testing.T, data []byte) map[string]string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range reader.File {
		rc, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, err)
		rc.Close()
		files[f.Name] = string(content)
	}
	return files
}

func TestFingerprintDir(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.txt":                "a\n",
		"dir b/c.txt":          "c",
		"dir/d.txt":            "d",
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\n",
	})
	// LC_ALL=C: find . -type f | sort | sed 's|^\./||' | xargs sha256sum | sha256sum
	const expected = "ed3c5d2535a76fa73263c0cc0e7e498af720bd391c7b1b59caccbef72711bf96"

	fp, err := fingerprintDir(dir)
	require.NoError(t, err)
	require.Equal(t, expected, fp)

	again, err := fingerprintDir(dir)
	require.NoError(t, err)
	require.Equal(t, fp, again)

	writeFiles(t, dir, map[string]string{"dir/d.txt": "changed"})
	changed, err := fingerprintDir(dir)
	require.NoError(t, err)
	require.NotEqual(t, fp, changed)
}

func TestFingerprintDirMissing(t *testing.T) {
	_, err := fingerprintDir(filepath.Join(t.TempDir(), "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestReplaceSymbolicName(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		expected string
	}{
		{
			name:     "SingleLine",
			manifest: "Manifest-Version: 1.0\nBundle-SymbolicName: MyIflow\nBundle-Version: 1.0.1\n",
			expected: "Manifest-Version: 1.0\nBundle-SymbolicName: MyIflow_E2E\nBundle-Version: 1.0.1\n",
		},
		{
			name:     "Directive",
			manifest: "Bundle-SymbolicName: MyIflow; singleton:=true\nBundle-Version: 1.0.1\n",
			expected: "Bundle-SymbolicName: MyIflow_E2E; singleton:=true\nBundle-Version: 1.0.1\n",
		},
		{
			name: "WrappedValueAndOriginKeyUntouched",
			manifest: "Bundle-SymbolicName: Electronic_Invoice_CDV_Provider_with_error_manageme\r\n nt\r\n" +
				"Bundle-Version: 1.0.1\r\n" +
				"Origin-Bundle-SymbolicName: Electronic_Invoice_CDV_Provider_with_error_m\r\n anagement\r\n",
			expected: "Bundle-SymbolicName: MyIflow_E2E\r\n" +
				"Bundle-Version: 1.0.1\r\n" +
				"Origin-Bundle-SymbolicName: Electronic_Invoice_CDV_Provider_with_error_m\r\n anagement\r\n",
		},
		{
			name:     "LongNewValueIsWrapped",
			manifest: "Bundle-SymbolicName: A\n",
			expected: "Bundle-SymbolicName: Electronic_Invoice_CDV_Provider_with_error_manageme\n nt_E2E\n",
		},
	}
	ids := map[string]string{"LongNewValueIsWrapped": "Electronic_Invoice_CDV_Provider_with_error_management_E2E"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := "MyIflow_E2E"
			if v, ok := ids[tt.name]; ok {
				id = v
			}
			out, err := replaceSymbolicName([]byte(tt.manifest), id)
			require.NoError(t, err)
			require.Equal(t, tt.expected, string(out))
			require.Equal(t, id, parseHeader(out, bundleSymbolicNameKey))
		})
	}
}

func TestReplaceSymbolicNameMissingKey(t *testing.T) {
	_, err := replaceSymbolicName([]byte("Bundle-Name: X\nOrigin-Bundle-SymbolicName: Y\n"), "Z")
	require.ErrorIs(t, err, ErrNoSymbolicName)
}

// parseHeader returns the value of key, joined across continuation lines, up to the first ';'.
func parseHeader(manifest []byte, key string) string {
	value := ""
	found := false
	for _, line := range bytes.Split(bytes.ReplaceAll(manifest, []byte("\r\n"), []byte("\n")), []byte("\n")) {
		s := string(line)
		switch {
		case found && len(s) > 0 && s[0] == ' ':
			value += s[1:]
		case found:
			found = false
		case len(s) >= len(key) && s[:len(key)] == key:
			found = true
			value = s[len(key):]
		}
	}
	if i := bytes.IndexByte([]byte(value), ';'); i >= 0 {
		value = value[:i]
	}
	return string(bytes.TrimSpace([]byte(value)))
}

func TestZipCopy(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0\nBundle-SymbolicName: MyIflow; singleton:=true\nBundle-Name: My Iflow\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
		"src/main/resources/parameters.prop":       "receiver_address=https://real\n",
	}
	writeFiles(t, dir, files)

	content, err := zipCopy(dir, "MyIflow_E2E")
	require.NoError(t, err)
	got := zipContents(t, content)
	require.Len(t, got, len(files))
	require.Equal(t, "Manifest-Version: 1.0\nBundle-SymbolicName: MyIflow_E2E; singleton:=true\nBundle-Name: My Iflow\n", got["META-INF/MANIFEST.MF"])
	for name, want := range files {
		if name != "META-INF/MANIFEST.MF" {
			require.Equal(t, want, got[name], name)
		}
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "META-INF", "MANIFEST.MF"))
	require.NoError(t, err)
	require.Equal(t, files["META-INF/MANIFEST.MF"], string(onDisk), "the original folder is not modified")
}

func TestZipCopyMissingManifest(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.txt": "a"})
	_, err := zipCopy(dir, "MyIflow_E2E")
	require.ErrorIs(t, err, os.ErrNotExist)
}

package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/itevia/inco/internal"
	"github.com/stretchr/testify/require"
)

func TestConfirm(t *testing.T) {
	for answer, want := range map[string]bool{
		"\n": false, "": false, "n\n": false, "no\n": false, "maybe\n": false,
		"y\n": true, "Y\n": true, "yes\n": true, " YES \r\n": true, "y": true,
	} {
		out := &bytes.Buffer{}
		got, err := confirm(strings.NewReader(answer), out, "Restore it? [y/N] ")
		require.NoError(t, err)
		require.Equal(t, want, got, "answer %q", answer)
		require.Equal(t, "Restore it? [y/N] ", out.String())
	}
}

// revertEnv is a profile home with the profile qua, whose tenant counts the
// requests it gets, and one backup of X.
func revertEnv(t *testing.T) (*atomic.Int32, string) {
	t.Helper()
	requests := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	home := t.TempDir()
	t.Setenv(internal.EnvIncoHome, home)
	t.Setenv(internal.EnvIncoProfile, "")
	for _, env := range []string{"CPI_TOKEN_URL", "CPI_API_URL", "CPI_CLIENT_ID", "CPI_CLIENT_SECRET"} {
		t.Setenv(env, "")
	}
	require.NoError(t, internal.AddProfile(home, "qua", internal.ProfileURLs{TokenURL: server.URL + "/token", APIURL: server.URL},
		internal.Credential{ClientID: "id", ClientSecret: "secret"}, false))

	dir := filepath.Join(home, "backups", "qua", "X")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	f, err := zw.Create("META-INF/MANIFEST.MF")
	require.NoError(t, err)
	_, _ = f.Write([]byte("Bundle-SymbolicName: X\r\nBundle-Version: 1.0.6\r\n"))
	require.NoError(t, zw.Close())
	base := filepath.Join(dir, "1.0.6-20261229T125804Z")
	require.NoError(t, os.WriteFile(base+".zip", buf.Bytes(), 0o600))
	require.NoError(t, os.WriteFile(base+".json", []byte(`{"artifact":"X","package":"Pay","version":"1.0.6","replacedBy":"1.0.7","promotedFrom":"dev","date":"2026-12-29T12:58:04Z"}`), 0o600))

	previous := profileFlag
	t.Cleanup(func() { profileFlag = previous })
	profileFlag = "qua"
	return requests, home
}

func TestRevertCommandLocalChecks(t *testing.T) {
	requests, _ := revertEnv(t)
	run := func(req revertRequest) (string, error) {
		out := &bytes.Buffer{}
		err := revertWith(req, strings.NewReader(""), false, out, &bytes.Buffer{})
		return out.String(), err
	}

	out, err := run(revertRequest{id: "X", list: true})
	require.NoError(t, err)
	require.Regexp(t, `20261229T125804Z\s+1\.0\.6\s+1\.0\.7\s+dev`, out)

	_, err = run(revertRequest{id: "X"})
	require.ErrorContains(t, err, "stdin is not a terminal: give --yes")

	_, err = run(revertRequest{id: "Y"})
	require.ErrorIs(t, err, internal.ErrNoBackup)

	_, err = run(revertRequest{id: "X", backup: "20260101T000000Z", yes: true})
	require.ErrorContains(t, err, "see inco artifacts revert X --list")

	_, err = run(revertRequest{id: "../X", list: true})
	require.Error(t, err)

	profileFlag = ""
	_, err = run(revertRequest{id: "X", list: true})
	require.ErrorContains(t, err, "select a profile with --profile")

	require.Zero(t, requests.Load(), "no request to the tenant")

	// With --yes, the tenant is called (and here fails).
	profileFlag = "qua"
	_, err = run(revertRequest{id: "X", yes: true})
	require.Error(t, err)
	require.NotZero(t, requests.Load())
}

func TestNoTerminalHint(t *testing.T) {
	require.Equal(t, "", noTerminalHint("linux"))
	require.Equal(t, "", noTerminalHint("darwin"))
	hint := noTerminalHint("windows")
	require.Contains(t, hint, "Git Bash")
	require.Contains(t, hint, "PowerShell or Windows Terminal")
}

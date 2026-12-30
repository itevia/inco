package internal

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfileFilesMissing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "inco")
	cfg, err := LoadProfileConfig(home)
	require.NoError(t, err)
	require.Empty(t, cfg.Profiles)
	creds, err := LoadProfileCredentials(home)
	require.NoError(t, err)
	require.Empty(t, creds)
}

func TestProfileFilesRoundTrip(t *testing.T) {
	home := filepath.Join(t.TempDir(), "inco")
	cfg := ProfileConfig{Current: "clientA_qua", Profiles: map[string]ProfileURLs{
		"clientA_qua": {TokenURL: "https://t", APIURL: "https://a"},
	}}
	creds := ProfileCredentials{"clientA_qua": {ClientID: "id", ClientSecret: "s#cr:et"}}
	require.NoError(t, SaveProfileCredentials(home, creds))
	require.NoError(t, SaveProfileConfig(home, cfg))

	assertMode(t, home, 0o700)
	assertMode(t, filepath.Join(home, "credentials.yaml"), 0o600)

	gotCfg, err := LoadProfileConfig(home)
	require.NoError(t, err)
	require.Equal(t, cfg, gotCfg)
	gotCreds, err := LoadProfileCredentials(home)
	require.NoError(t, err)
	require.Equal(t, creds, gotCreds)

	entries, err := os.ReadDir(home)
	require.NoError(t, err)
	require.Len(t, entries, 2, "no temporary file left")
}

func TestProfileCredentialsUnsafeMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not apply Unix modes, and inco does not check them there")
	}
	for _, mode := range []os.FileMode{0o644, 0o640, 0o604} {
		home := t.TempDir()
		path := filepath.Join(home, "credentials.yaml")
		require.NoError(t, os.WriteFile(path, []byte("a: {clientID: x, clientSecret: y}\n"), 0o600))
		require.NoError(t, os.Chmod(path, mode))
		_, err := LoadProfileCredentials(home)
		require.ErrorIs(t, err, ErrUnsafeFile)
		require.ErrorContains(t, err, path)
		require.ErrorContains(t, err, "chmod 600")
	}
}

func TestProfileFileUndecodable(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("profiles: hello\n"), 0o644))
	_, err := LoadProfileConfig(home)
	require.ErrorContains(t, err, path)
}

func TestValidateProfileName(t *testing.T) {
	for _, name := range []string{"clientA_qua", "a-b.c", "X1"} {
		require.NoError(t, ValidateProfileName(name))
	}
	for _, name := range []string{"", "client A", "a/b", "é"} {
		require.ErrorIs(t, ValidateProfileName(name), ErrProfileName)
	}
}

// profileHome writes two profiles, A active, and returns the folder.
func profileHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "inco")
	require.NoError(t, SaveProfileCredentials(home, ProfileCredentials{
		"A": {ClientID: "idA", ClientSecret: "secretA"},
		"B": {ClientID: "idB", ClientSecret: "secretB"},
	}))
	require.NoError(t, SaveProfileConfig(home, ProfileConfig{Current: "A", Profiles: map[string]ProfileURLs{
		"A": {TokenURL: "https://tA", APIURL: "https://aA"},
		"B": {TokenURL: "https://tB", APIURL: "https://aB"},
		"C": {TokenURL: "https://tC", APIURL: "https://aC"},
	}}))
	return home
}

func envOf(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestResolveConnectionOrder(t *testing.T) {
	home := profileHome(t)
	for name, tt := range map[string]struct {
		flag, env, profile, source string
	}{
		"Active": {profile: "A", source: SourceCurrent},
		"Env":    {env: "B", profile: "B", source: SourceEnv},
		"Flag":   {flag: "B", env: "A", profile: "B", source: SourceFlag},
	} {
		t.Run(name, func(t *testing.T) {
			conn, err := ResolveConnection(tt.flag, envOf(map[string]string{EnvIncoProfile: tt.env}), home, Config{})
			require.NoError(t, err)
			require.Equal(t, tt.profile, conn.Profile)
			require.Equal(t, tt.source, conn.Source)
			require.Equal(t, "https://a"+tt.profile, conn.APIURL)
			require.Equal(t, "https://t"+tt.profile, conn.TokenURL)
			require.Equal(t, "id"+tt.profile, conn.ClientID)
			require.Equal(t, "secret"+tt.profile, conn.ClientSecret)
			require.Empty(t, conn.Ignored)
		})
	}
}

func TestResolveConnectionWithoutProfile(t *testing.T) {
	home := filepath.Join(t.TempDir(), "inco")
	require.NoError(t, SaveProfileConfig(home, ProfileConfig{Profiles: map[string]ProfileURLs{"A": {APIURL: "https://aA"}}}))
	// An unsafe credentials file is not read without a profile.
	require.NoError(t, os.WriteFile(filepath.Join(home, "credentials.yaml"), []byte("{}\n"), 0o644))
	env := envOf(map[string]string{EnvCPITokenURL: "https://envT", EnvCPIAPIURL: "https://envA", EnvCPIClientID: "envID", EnvCPIClientSecret: "envSecret"})

	conn, err := ResolveConnection("", env, home, Config{IntegrationSuiteAPIURL: "https://yamlA"})
	require.NoError(t, err)
	require.Equal(t, Connection{TokenURL: "https://envT", APIURL: "https://yamlA", ClientID: "envID", ClientSecret: "envSecret"}, conn)

	conn, err = ResolveConnection("", env, filepath.Join(t.TempDir(), "missing"), Config{})
	require.NoError(t, err)
	require.Equal(t, "https://envA", conn.APIURL)
}

func TestResolveConnectionErrors(t *testing.T) {
	home := profileHome(t)
	_, err := ResolveConnection("Z", envOf(nil), home, Config{})
	require.ErrorIs(t, err, ErrUnknownProfile)
	require.ErrorContains(t, err, `"Z"`)

	_, err = ResolveConnection("C", envOf(nil), home, Config{})
	require.ErrorContains(t, err, `profile "C" has no credentials`)

	if runtime.GOOS != "windows" {
		require.NoError(t, os.Chmod(filepath.Join(home, "credentials.yaml"), 0o644))
		_, err = ResolveConnection("", envOf(nil), home, Config{})
		require.ErrorIs(t, err, ErrUnsafeFile)
	}
}

func TestResolveConnectionIgnored(t *testing.T) {
	home := profileHome(t)
	env := envOf(map[string]string{EnvCPIAPIURL: "https://envA", EnvCPIClientID: "envID"})
	conn, err := ResolveConnection("", env, home, Config{IntegrationSuiteTokenURL: "https://yamlT", IntegrationSuiteAPIURL: "https://yamlA"})
	require.NoError(t, err)
	require.Equal(t, []string{EnvCPIAPIURL, EnvCPIClientID, "tokenURL", "url"}, conn.Ignored)
	require.Equal(t, "https://aA", conn.APIURL)
	require.Equal(t, "https://tA", conn.TokenURL)
	require.Equal(t, "idA", conn.ClientID)
}

func TestAddProfile(t *testing.T) {
	home := filepath.Join(t.TempDir(), "inco")
	urls := ProfileURLs{TokenURL: "https://t", APIURL: "https://a"}
	require.ErrorIs(t, AddProfile(home, "client A", urls, Credential{ClientID: "c", ClientSecret: "s"}, false), ErrProfileName)
	require.ErrorContains(t, AddProfile(home, "A", urls, Credential{ClientID: "c"}, false), "client secret is empty")
	_, err := os.Stat(home)
	require.ErrorIs(t, err, os.ErrNotExist, "nothing written on error")

	require.NoError(t, AddProfile(home, "A", urls, Credential{ClientID: "c", ClientSecret: "s1"}, false))
	require.NoError(t, UseProfile(home, "A"))
	require.ErrorIs(t, AddProfile(home, "A", urls, Credential{ClientID: "c", ClientSecret: "s2"}, false), ErrProfileExists)
	creds, err := LoadProfileCredentials(home)
	require.NoError(t, err)
	require.Equal(t, "s1", creds["A"].ClientSecret)

	require.NoError(t, AddProfile(home, "A", urls, Credential{ClientID: "c", ClientSecret: "s2"}, true))
	creds, err = LoadProfileCredentials(home)
	require.NoError(t, err)
	require.Equal(t, "s2", creds["A"].ClientSecret)
	cfg, err := LoadProfileConfig(home)
	require.NoError(t, err)
	require.Equal(t, "A", cfg.Current, "add never changes the active profile")
}

func TestUseAndRemoveProfile(t *testing.T) {
	home := profileHome(t)
	require.ErrorIs(t, UseProfile(home, "Z"), ErrUnknownProfile)
	require.NoError(t, UseProfile(home, "B"))

	wasActive, err := RemoveProfile(home, "A")
	require.NoError(t, err)
	require.False(t, wasActive)
	wasActive, err = RemoveProfile(home, "B")
	require.NoError(t, err)
	require.True(t, wasActive)
	_, err = RemoveProfile(home, "B")
	require.ErrorIs(t, err, ErrUnknownProfile)

	cfg, err := LoadProfileConfig(home)
	require.NoError(t, err)
	require.Empty(t, cfg.Current)
	require.Equal(t, []string{"C"}, cfg.ProfileNames())
	creds, err := LoadProfileCredentials(home)
	require.NoError(t, err)
	require.Empty(t, creds)
}

func TestRenderProfiles(t *testing.T) {
	home := profileHome(t)
	cfg, err := LoadProfileConfig(home)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, RenderProfiles(cfg, &out))
	require.Equal(t, ""+
		"   NAME  API URL\n"+
		"*  A     https://aA\n"+
		"   B     https://aB\n"+
		"   C     https://aC\n", out.String())

	out.Reset()
	require.NoError(t, RenderCurrentProfile("", envOf(map[string]string{EnvIncoProfile: "B"}), cfg, &out))
	require.Equal(t, ""+
		"Profile    B\n"+
		"Source     INCO_PROFILE\n"+
		"Token URL  https://tB\n"+
		"API URL    https://aB\n", out.String())
	require.NotContains(t, out.String(), "idB")

	out.Reset()
	require.NoError(t, RenderCurrentProfile("", envOf(nil), ProfileConfig{}, &out))
	require.Equal(t, "no profile: the CPI_* variables are used\n", out.String())
	require.ErrorIs(t, RenderCurrentProfile("Z", envOf(nil), cfg, &out), ErrUnknownProfile)

	out.Reset()
	require.NoError(t, RenderProfiles(ProfileConfig{}, &out))
	require.Contains(t, out.String(), "no profile")
}

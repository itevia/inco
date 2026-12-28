package internal

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"text/tabwriter"

	"github.com/goccy/go-yaml"
)

const (
	// EnvIncoHome names the folder of the profile files, ~/.inco by default.
	EnvIncoHome = "INCO_HOME"
	// EnvIncoProfile names the profile to use, before the active profile.
	EnvIncoProfile = "INCO_PROFILE"

	profileConfigFile      = "config.yaml"
	profileCredentialsFile = "credentials.yaml"
)

var (
	ErrUnknownProfile = errors.New("unknown profile")
	ErrProfileExists  = errors.New("profile already exists")
	ErrProfileName    = errors.New("invalid profile name")
	ErrUnsafeFile     = errors.New("file readable by other users")

	profileNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// ProfileURLs are the tenant URLs of a profile, kept in config.yaml.
type ProfileURLs struct {
	TokenURL string `yaml:"tokenURL"`
	APIURL   string `yaml:"apiURL"`
}

// ProfileConfig is config.yaml: the active profile and the URLs of each profile.
type ProfileConfig struct {
	Current  string                 `yaml:"current,omitempty"`
	Profiles map[string]ProfileURLs `yaml:"profiles,omitempty"`
}

// Credential is the API client of a profile, kept in credentials.yaml.
type Credential struct {
	ClientID     string `yaml:"clientID"`
	ClientSecret string `yaml:"clientSecret"`
}

// ProfileCredentials is credentials.yaml: the credential of each profile.
type ProfileCredentials map[string]Credential

// ProfileHome returns the folder of the profile files: $INCO_HOME, or ~/.inco.
func ProfileHome(getenv func(string) string) (string, error) {
	if home := getenv(EnvIncoHome); home != "" {
		return home, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the home folder, set %s: %w", EnvIncoHome, err)
	}
	return filepath.Join(userHome, ".inco"), nil
}

// ValidateProfileName checks that a profile name holds only letters, digits,
// '_', '-' and '.'.
func ValidateProfileName(name string) error {
	if !profileNamePattern.MatchString(name) {
		return fmt.Errorf("%w %q: use only letters, digits, '_', '-' and '.'", ErrProfileName, name)
	}
	return nil
}

// ProfileNames returns the names of the profiles, sorted.
func (c ProfileConfig) ProfileNames() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// LoadProfileConfig reads config.yaml. A missing file is an empty config.
func LoadProfileConfig(home string) (ProfileConfig, error) {
	var cfg ProfileConfig
	err := loadProfileFile(filepath.Join(home, profileConfigFile), &cfg, false)
	return cfg, err
}

// LoadProfileCredentials reads credentials.yaml. A missing file is empty. Except
// on Windows, a file that the group or other users can access is refused.
func LoadProfileCredentials(home string) (ProfileCredentials, error) {
	creds := ProfileCredentials{}
	err := loadProfileFile(filepath.Join(home, profileCredentialsFile), &creds, true)
	return creds, err
}

func loadProfileFile(path string, out any, private bool) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if private && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o, run: chmod 600 %s (on a filesystem without Unix modes, such as /mnt/c under WSL, set %s to a folder on the Linux filesystem)",
			ErrUnsafeFile, path, info.Mode().Perm(), path, EnvIncoHome)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s cannot be read: %w", path, err)
	}
	return nil
}

// SaveProfileConfig writes config.yaml as a whole.
func SaveProfileConfig(home string, cfg ProfileConfig) error {
	return saveProfileFile(home, profileConfigFile, cfg, 0o644)
}

// SaveProfileCredentials writes credentials.yaml as a whole, with mode 600.
func SaveProfileCredentials(home string, creds ProfileCredentials) error {
	return saveProfileFile(home, profileCredentialsFile, creds, 0o600)
}

// saveProfileFile writes a temporary file in home, then renames it over the
// target, so that an interrupted write leaves the previous file in place.
func saveProfileFile(home, name string, value any, mode fs.FileMode) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	data, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, "."+name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(home, name))
}

// The CPI_* variables of the connection without profile.
const (
	EnvCPITokenURL     = "CPI_TOKEN_URL"
	EnvCPIAPIURL       = "CPI_API_URL"
	EnvCPIClientID     = "CPI_CLIENT_ID"
	EnvCPIClientSecret = "CPI_CLIENT_SECRET"
)

// Sources of the profile name of a Connection.
const (
	SourceFlag    = "--profile"
	SourceEnv     = EnvIncoProfile
	SourceCurrent = "active profile"
)

// Connection is the tenant a command calls and the API client it uses.
// Profile is empty when the connection comes from the CPI_* variables and the
// manifest. Ignored names the settings a profile overrode.
type Connection struct {
	Profile      string
	Source       string
	TokenURL     string
	APIURL       string
	ClientID     string
	ClientSecret string
	Ignored      []string
}

// SelectedProfile returns the profile name chosen by the flag, then
// INCO_PROFILE, then the active profile of config.yaml, with its source. An
// empty name means that no profile is selected.
func SelectedProfile(flag string, getenv func(string) string, cfg ProfileConfig) (name, source string) {
	switch {
	case flag != "":
		return flag, SourceFlag
	case getenv(EnvIncoProfile) != "":
		return getenv(EnvIncoProfile), SourceEnv
	case cfg.Current != "":
		return cfg.Current, SourceCurrent
	}
	return "", ""
}

// ResolveConnection chooses the connection of a command. A selected profile
// gives the whole connection; otherwise the URLs come from the manifest, then
// from CPI_TOKEN_URL and CPI_API_URL, and the client from CPI_CLIENT_ID and
// CPI_CLIENT_SECRET. credentials.yaml is read only when a profile is selected.
func ResolveConnection(flag string, getenv func(string) string, home string, manifest Config) (Connection, error) {
	cfg, err := LoadProfileConfig(home)
	if err != nil {
		return Connection{}, err
	}
	name, source := SelectedProfile(flag, getenv, cfg)
	if name == "" {
		conn := Connection{
			TokenURL:     manifest.IntegrationSuiteTokenURL,
			APIURL:       manifest.IntegrationSuiteAPIURL,
			ClientID:     getenv(EnvCPIClientID),
			ClientSecret: getenv(EnvCPIClientSecret),
		}
		if conn.TokenURL == "" {
			conn.TokenURL = getenv(EnvCPITokenURL)
		}
		if conn.APIURL == "" {
			conn.APIURL = getenv(EnvCPIAPIURL)
		}
		return conn, nil
	}
	urls, ok := cfg.Profiles[name]
	if !ok {
		return Connection{}, fmt.Errorf("%w %q (from %s): see inco profile list", ErrUnknownProfile, name, source)
	}
	creds, err := LoadProfileCredentials(home)
	if err != nil {
		return Connection{}, err
	}
	cred, ok := creds[name]
	if !ok {
		return Connection{}, fmt.Errorf("profile %q has no credentials in %s: add it again with inco profile add %s --force",
			name, filepath.Join(home, profileCredentialsFile), name)
	}
	conn := Connection{Profile: name, Source: source, TokenURL: urls.TokenURL, APIURL: urls.APIURL,
		ClientID: cred.ClientID, ClientSecret: cred.ClientSecret}
	for _, env := range []string{EnvCPITokenURL, EnvCPIAPIURL, EnvCPIClientID, EnvCPIClientSecret} {
		if getenv(env) != "" {
			conn.Ignored = append(conn.Ignored, env)
		}
	}
	if manifest.IntegrationSuiteTokenURL != "" {
		conn.Ignored = append(conn.Ignored, "tokenURL")
	}
	if manifest.IntegrationSuiteAPIURL != "" {
		conn.Ignored = append(conn.Ignored, "url")
	}
	return conn, nil
}

// AddProfile writes the URLs and the credential of a profile. An existing
// profile is replaced only with force. The credential is written first: a
// profile is usable only once it is in config.yaml.
func AddProfile(home, name string, urls ProfileURLs, cred Credential, force bool) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	for flag, value := range map[string]string{"--token-url": urls.TokenURL, "--api-url": urls.APIURL, "--client-id": cred.ClientID, "client secret": cred.ClientSecret} {
		if value == "" {
			return fmt.Errorf("%s is empty", flag)
		}
	}
	cfg, err := LoadProfileConfig(home)
	if err != nil {
		return err
	}
	if _, ok := cfg.Profiles[name]; ok && !force {
		return fmt.Errorf("%w %q: use --force to replace it", ErrProfileExists, name)
	}
	creds, err := LoadProfileCredentials(home)
	if err != nil {
		return err
	}
	creds[name] = cred
	if err := SaveProfileCredentials(home, creds); err != nil {
		return err
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]ProfileURLs{}
	}
	cfg.Profiles[name] = urls
	return SaveProfileConfig(home, cfg)
}

// UseProfile makes a profile active.
func UseProfile(home, name string) error {
	cfg, err := LoadProfileConfig(home)
	if err != nil {
		return err
	}
	if _, ok := cfg.Profiles[name]; !ok {
		return fmt.Errorf("%w %q: see inco profile list", ErrUnknownProfile, name)
	}
	cfg.Current = name
	return SaveProfileConfig(home, cfg)
}

// RemoveProfile removes a profile from both files, and reports whether it was
// the active profile.
func RemoveProfile(home, name string) (wasActive bool, err error) {
	cfg, err := LoadProfileConfig(home)
	if err != nil {
		return false, err
	}
	if _, ok := cfg.Profiles[name]; !ok {
		return false, fmt.Errorf("%w %q: see inco profile list", ErrUnknownProfile, name)
	}
	creds, err := LoadProfileCredentials(home)
	if err != nil {
		return false, err
	}
	delete(cfg.Profiles, name)
	wasActive = cfg.Current == name
	if wasActive {
		cfg.Current = ""
	}
	if err := SaveProfileConfig(home, cfg); err != nil {
		return false, err
	}
	if _, ok := creds[name]; ok {
		delete(creds, name)
		if err := SaveProfileCredentials(home, creds); err != nil {
			return wasActive, err
		}
	}
	return wasActive, nil
}

// RenderProfiles writes the profiles sorted by name with their API URL, the
// active one marked with '*'. It never writes a client ID or a secret.
func RenderProfiles(cfg ProfileConfig, w io.Writer) error {
	names := cfg.ProfileNames()
	if len(names) == 0 {
		_, err := fmt.Fprintln(w, "no profile: add one with inco profile add <name>")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\tNAME\tAPI URL")
	for _, name := range names {
		mark := ""
		if name == cfg.Current {
			mark = "*"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", mark, name, cfg.Profiles[name].APIURL)
	}
	return tw.Flush()
}

// RenderCurrentProfile writes the profile a command would use, where its
// choice comes from, and its URLs.
func RenderCurrentProfile(flag string, getenv func(string) string, cfg ProfileConfig, w io.Writer) error {
	name, source := SelectedProfile(flag, getenv, cfg)
	if name == "" {
		_, err := fmt.Fprintln(w, "no profile: the CPI_* variables are used")
		return err
	}
	urls, ok := cfg.Profiles[name]
	if !ok {
		return fmt.Errorf("%w %q (from %s): see inco profile list", ErrUnknownProfile, name, source)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "Profile\t%s\nSource\t%s\nToken URL\t%s\nAPI URL\t%s\n", name, source, urls.TokenURL, urls.APIURL)
	return tw.Flush()
}

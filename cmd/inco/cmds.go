package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/itevia/inco/internal"
	"golang.org/x/term"
)

const (
	// Env variables to access CPI
	ENV_CPI_USER      = internal.EnvCPIClientID
	ENV_CPI_PASSWORD  = internal.EnvCPIClientSecret
	ENV_CPI_TOKEN_URL = internal.EnvCPITokenURL
	ENV_CPI_API_URL   = internal.EnvCPIAPIURL

	downloadTimeout = time.Second * 60
)

const configPath = "inco.yaml"

// obsoleteKeysWarning makes sure the warning about obsolete manifest keys is
// printed at most once per run.
var obsoleteKeysWarning sync.Once

// readManifest reads inco.yaml and warns on stderr about the keys that inco no
// longer reads.
func readManifest() ([]byte, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	if keys := internal.ObsoleteKeys(data); len(keys) > 0 {
		obsoleteKeysWarning.Do(func() {
			fmt.Fprintf(os.Stderr, "warning: %s %s no longer used by inco: remove %s from %s\n",
				strings.Join(keys, ", "), plural(len(keys), "is", "are"), plural(len(keys), "it", "them"), configPath)
		})
	}
	return data, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// profileFlag is the --profile flag of the command that runs.
var profileFlag string

// resolveConnection chooses the tenant connection of the command, and warns on
// stderr about the settings the profile overrides. As kubectl, it does not
// print the profile in use: inco profile current shows it.
func resolveConnection(manifest internal.Config) (internal.Connection, error) {
	home, err := internal.ProfileHome(os.Getenv)
	if err != nil {
		return internal.Connection{}, err
	}
	conn, err := internal.ResolveConnection(profileFlag, os.Getenv, home, manifest)
	if err != nil {
		return internal.Connection{}, err
	}
	if conn.Profile != "" && len(conn.Ignored) > 0 {
		fmt.Fprintf(os.Stderr, "warning: %s %s ignored: profile %s is used (from %s)\n",
			strings.Join(conn.Ignored, ", "), plural(len(conn.Ignored), "is", "are"), conn.Profile, conn.Source)
	}
	return conn, nil
}

// withConnection replaces the URLs of the manifest with the resolved connection.
func withConnection(config internal.Config) (internal.Config, string, string, error) {
	conn, err := resolveConnection(config)
	if err != nil {
		return internal.Config{}, "", "", err
	}
	config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL = conn.TokenURL, conn.APIURL
	return config, conn.ClientID, conn.ClientSecret, nil
}

// loadConfigWithEnv reads the manifest and resolves the tenant connection.
func loadConfigWithEnv() (config internal.Config, clientID, clientSecret string, err error) {
	cfgBytes, err := readManifest()
	if err != nil {
		return internal.Config{}, "", "", err
	}
	if config, err = internal.LoadConfig(cfgBytes); err != nil {
		return internal.Config{}, "", "", err
	}
	return withConnection(config)
}

// artifactSelection holds the --artifacts and --packages flags of pull and push.
type artifactSelection struct {
	artifactsSet bool
	artifacts    []string
	packagesSet  bool
	packages     []string
}

// selective reports whether a selection flag was given.
func (s artifactSelection) selective() bool {
	return s.artifactsSet || s.packagesSet
}

// selectArtifacts returns the entries of artifacts chosen by s.
func (s artifactSelection) selectArtifacts(artifacts []internal.Artifact) ([]internal.Artifact, error) {
	ids := internal.ParseSelectionValues(s.artifacts)
	packages := internal.ParseSelectionValues(s.packages)
	if s.artifactsSet && len(ids) == 0 {
		return nil, fmt.Errorf("%w: --artifacts given without a value", internal.ErrSelection)
	}
	if s.packagesSet && len(packages) == 0 {
		return nil, fmt.Errorf("%w: --packages given without a value", internal.ErrSelection)
	}
	return internal.SelectArtifacts(artifacts, ids, packages)
}

func runPull(selection artifactSelection) error {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	artifacts := config.Artifacts
	if selection.selective() {
		if artifacts, err = selection.selectArtifacts(artifacts); err != nil {
			return err
		}
	} else if len(artifacts) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	pull := internal.PullArtifacts
	if selection.selective() {
		pull = internal.PullChangedArtifacts
	}
	if err := pull(btpclient, ".", artifacts); err != nil {
		return err
	}
	fmt.Println("Pull completed !")
	return nil
}

func runPush(selection artifactSelection) error {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	artifacts := config.Artifacts
	if selection.selective() {
		if artifacts, err = selection.selectArtifacts(artifacts); err != nil {
			return err
		}
	} else if len(artifacts) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if selection.selective() {
		err = internal.PushChangedArtifacts(btpclient, ".", artifacts)
	} else {
		err = internal.PushArtifacts(btpclient, ".", artifacts)
	}
	if err != nil {
		return err
	}
	fmt.Println("Push completed !")
	return nil
}

// loadProjectArtifacts reads the manifest and returns the selected artifacts
// and a client for the tenant. ok is false, after a message, when no artifact
// is declared and nothing is selected.
func loadProjectArtifacts(selection artifactSelection) (client *internal.BTPClient, artifacts []internal.Artifact, ok bool, err error) {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return nil, nil, false, err
	}
	artifacts = config.Artifacts
	if selection.selective() {
		if artifacts, err = selection.selectArtifacts(artifacts); err != nil {
			return nil, nil, false, err
		}
	} else if len(artifacts) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil, nil, false, nil
	}
	client = internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	return client, artifacts, true, nil
}

// runStatus compares the selected artifacts of the manifest with the tenant,
// prints one line per artifact and returns the exit status of the comparison.
func runStatus(selection artifactSelection) (exit int, err error) {
	client, artifacts, ok, err := loadProjectArtifacts(selection)
	if err != nil || !ok {
		return 0, err
	}
	entries, err := internal.ProjectStatus(client, ".", artifacts)
	if err != nil {
		return 0, err
	}
	var out bytes.Buffer
	if err := internal.RenderProjectStatus(entries, &out); err != nil {
		return 0, err
	}
	if _, err := os.Stdout.Write(out.Bytes()); err != nil {
		return 0, err
	}
	printLineEndingNote(internal.LineEndingFiles(entries))
	return internal.ProjectStatusExit(entries), nil
}

// printLineEndingNote prints on stderr the note about files that differ only
// by line endings, when there are some.
func printLineEndingNote(n int) {
	if note := internal.LineEndingNote(n); note != "" {
		fmt.Fprintln(os.Stderr, note)
	}
}

// runDiff prints the line differences between the tenant and the selected
// artifacts of the manifest, and returns the exit status of the comparison.
func runDiff(selection artifactSelection) (exit int, err error) {
	client, artifacts, ok, err := loadProjectArtifacts(selection)
	if err != nil || !ok {
		return 0, err
	}
	entries, err := internal.ProjectDiff(client, ".", artifacts, os.Stdout, os.Stderr, useColors())
	if err != nil {
		return 0, err
	}
	printLineEndingNote(internal.LineEndingFiles(entries))
	return internal.ProjectStatusExit(entries), nil
}

func runE2EDeploy(suite string, deployTimeout time.Duration) error {
	suites, err := internal.ParseSuites(suite)
	if err != nil {
		return err
	}
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	if len(internal.SelectE2E(config.Artifacts, suites)) == 0 {
		if suite == "" {
			fmt.Println("No end-to-end deployment declared in", configPath)
		} else {
			fmt.Printf("No end-to-end deployment declared for the %s suite in %s\n", suite, configPath)
		}
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if err := internal.DeployE2E(btpclient, ".", config.Artifacts, suites, deployTimeout); err != nil {
		return err
	}
	fmt.Println("End-to-end deployment completed !")
	return nil
}

// loadInventoryConfig resolves the tenant settings of the inventory commands.
// Unlike loadConfigWithEnv, a missing inco.yaml is not an error: the URLs then
// come from the CPI_* variables. A URL still empty is an error.
func loadInventoryConfig() (config internal.Config, clientID, clientSecret string, err error) {
	cfgBytes, err := readManifest()
	switch {
	case err == nil:
		if config, err = internal.LoadConfig(cfgBytes); err != nil {
			return internal.Config{}, "", "", err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return internal.Config{}, "", "", err
	}
	if config, clientID, clientSecret, err = withConnection(config); err != nil {
		return internal.Config{}, "", "", err
	}
	if config.IntegrationSuiteTokenURL == "" {
		return internal.Config{}, "", "", fmt.Errorf("no token URL: set %s or tokenURL in %s", ENV_CPI_TOKEN_URL, configPath)
	}
	if config.IntegrationSuiteAPIURL == "" {
		return internal.Config{}, "", "", fmt.Errorf("no API URL: set %s or url in %s", ENV_CPI_API_URL, configPath)
	}
	return config, clientID, clientSecret, nil
}

func newInventoryClient() (*internal.BTPClient, error) {
	config, clientID, clientSecret, err := loadInventoryConfig()
	if err != nil {
		return nil, err
	}
	return internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret), nil
}

// runPackagesList prints the packages of the tenant. The output is rendered
// in memory and written to stdout only when everything succeeded.
func runPackagesList(asJSON bool) error {
	client, err := newInventoryClient()
	if err != nil {
		return err
	}
	packages, err := internal.ListInventoryPackages(client)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderPackages(packages, &out, asJSON); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

// runArtifactsList prints the artifacts of the selected packages and types.
// The flags are checked before any configuration is read or request is sent.
func runArtifactsList(packages, types []string, asJSON bool) error {
	kinds, err := internal.ParseArtifactTypes(types)
	if err != nil {
		return err
	}
	packageIDs := internal.ParsePackageIDs(packages)
	client, err := newInventoryClient()
	if err != nil {
		return err
	}
	artifacts, err := internal.ListInventoryArtifacts(client, packageIDs, kinds)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderArtifacts(artifacts, &out, asJSON); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

// runArtifactsInspect prints the designtime information of the iFlow id.
func runArtifactsInspect(id, version string, withResources, asJSON bool) error {
	config, clientID, clientSecret, err := loadInventoryConfig()
	if err != nil {
		return err
	}
	version, err = internal.ResolveInspectVersion(config.Artifacts, id, version)
	if err != nil {
		return err
	}
	client := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	inspection, err := internal.InspectArtifact(client, id, version, withResources)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderInspection(inspection, &out, asJSON); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

// profileHome returns the folder of the profile files.
func profileHome() (string, error) {
	return internal.ProfileHome(os.Getenv)
}

// runProfileAdd writes a profile. The secret is read from stdin with
// fromStdin, otherwise from the terminal without echo.
func runProfileAdd(name string, urls internal.ProfileURLs, clientID string, fromStdin, force bool) error {
	if err := internal.ValidateProfileName(name); err != nil {
		return err
	}
	home, err := profileHome()
	if err != nil {
		return err
	}
	secret, err := readClientSecret(fromStdin)
	if err != nil {
		return err
	}
	if err := internal.AddProfile(home, name, urls, internal.Credential{ClientID: clientID, ClientSecret: secret}, force); err != nil {
		return err
	}
	fmt.Printf("profile %s added in %s, make it active with: inco profile use %s\n", name, home, name)
	return nil
}

// readClientSecret reads the client secret from stdin or from the terminal.
func readClientSecret(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("stdin is not a terminal: give the client secret on stdin with --client-secret-stdin%s", noTerminalHint(runtime.GOOS))
	}
	fmt.Fprint(os.Stderr, "Client secret: ")
	secret, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(secret)), nil
}

func runProfileList() error {
	home, err := profileHome()
	if err != nil {
		return err
	}
	cfg, err := internal.LoadProfileConfig(home)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderProfiles(cfg, &out); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

func runProfileUse(name string) error {
	home, err := profileHome()
	if err != nil {
		return err
	}
	if err := internal.UseProfile(home, name); err != nil {
		return err
	}
	fmt.Printf("profile %s is active\n", name)
	return nil
}

func runProfileCurrent() error {
	home, err := profileHome()
	if err != nil {
		return err
	}
	cfg, err := internal.LoadProfileConfig(home)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderCurrentProfile(profileFlag, os.Getenv, cfg, &out); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

func runProfileRemove(name string) error {
	home, err := profileHome()
	if err != nil {
		return err
	}
	wasActive, err := internal.RemoveProfile(home, name)
	if err != nil {
		return err
	}
	fmt.Printf("profile %s removed\n", name)
	if wasActive {
		fmt.Println("no profile is active: the commands now use the CPI_* variables, or run: inco profile use <name>")
	}
	return nil
}

// runConfigValidate checks the manifest of the current folder offline and
// prints the findings. It returns 1 when the manifest holds an error.
func runConfigValidate() (int, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return 0, err
	}
	validation := internal.ValidateManifest(data)
	if finding, ok := internal.CheckLineEndingRule("."); ok {
		validation.Findings = append(validation.Findings, finding)
	}
	if err := internal.RenderValidation(validation, configPath, os.Stdout); err != nil {
		return 0, err
	}
	if validation.Errors() > 0 {
		return compareExitDifferent, nil
	}
	return 0, nil
}

// runInit creates the manifest in the current folder. With packages, it
// declares their iFlows, read from the tenant with the CPI_* variables only,
// and writes the file only once every request has succeeded.
func runInit(packagesSet bool, packages []string) error {
	if _, err := os.Lstat(configPath); err == nil {
		return fmt.Errorf("%s already exists: inco init only creates a new project", configPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	packageIDs := internal.ParsePackageIDs(packages)
	if packagesSet && len(packageIDs) == 0 {
		return fmt.Errorf("--packages needs at least one package ID")
	}
	iflows := []internal.PackageArtifact{}
	if len(packageIDs) > 0 {
		conn, err := resolveConnection(internal.Config{})
		if err != nil {
			return err
		}
		if conn.Profile == "" {
			for _, name := range []string{ENV_CPI_TOKEN_URL, ENV_CPI_API_URL, ENV_CPI_USER, ENV_CPI_PASSWORD} {
				if os.Getenv(name) == "" {
					return fmt.Errorf("%s is not set: without a profile, inco init --packages reads the tenant with the CPI_* variables", name)
				}
			}
		}
		client := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, conn.TokenURL, conn.APIURL, conn.ClientID, conn.ClientSecret)
		if iflows, err = internal.ListPackageIflows(client, packageIDs); err != nil {
			return err
		}
	}
	content, err := internal.RenderManifest(iflows)
	if err != nil {
		return err
	}
	if err := writeNewFile(configPath, content); err != nil {
		return err
	}
	attributes, err := internal.EnsureGitAttributes(".")
	if err != nil {
		return fmt.Errorf("created %s, but writing %s failed: %w; add the line %q to it", configPath, internal.GitAttributesFile, err, internal.LineEndingRule)
	}
	if len(packageIDs) == 0 {
		fmt.Printf("created %s with no artifact\n", configPath)
	} else {
		fmt.Printf("created %s with %d %s from %d %s\n", configPath,
			len(iflows), plural(len(iflows), "iFlow", "iFlows"), len(packageIDs), plural(len(packageIDs), "package", "packages"))
	}
	switch attributes {
	case internal.GitAttributesCreated:
		fmt.Printf("created %s: git keeps the artifacts as on the tenant, without line-ending conversion\n", internal.GitAttributesFile)
	case internal.GitAttributesCompleted:
		fmt.Printf("added %q to %s: git keeps the artifacts as on the tenant, without line-ending conversion\n", internal.LineEndingRule, internal.GitAttributesFile)
	default:
		fmt.Printf("%s already keeps the artifacts without line-ending conversion\n", internal.GitAttributesFile)
	}
	if len(packageIDs) == 0 {
		return nil
	}
	if len(iflows) > 0 {
		fmt.Println("next: inco pull")
	}
	return nil
}

// writeNewFile writes content to path, which must not exist. A partial file
// is removed if the write fails.
func writeNewFile(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists: inco init only creates a new project", path)
		}
		return err
	}
	_, err = file.Write(content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// runArtifactsRuntime prints the runtime state of the deployed artifact id.
func runArtifactsRuntime(id string, asJSON bool) error {
	if err := internal.ValidateArtifactID(id); err != nil {
		return err
	}
	client, err := newInventoryClient()
	if err != nil {
		return err
	}
	inspection, err := internal.InspectRuntime(client, id)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := internal.RenderRuntime(inspection, &out, asJSON); err != nil {
		return err
	}
	_, err = os.Stdout.Write(out.Bytes())
	return err
}

// loadArtifact reads the local and tenant contents of the iFlow id.
func loadArtifact(id, path, version string) (internal.ArtifactContents, error) {
	config, clientID, clientSecret, err := loadInventoryConfig()
	if err != nil {
		return internal.ArtifactContents{}, err
	}
	target, err := internal.ResolveStatusTarget(config.Artifacts, ".", id, path, version)
	if err != nil {
		return internal.ArtifactContents{}, err
	}
	client := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	return internal.LoadArtifact(client, target)
}

// runArtifactsStatus compares the local content of the iFlow id with the tenant
// and prints the result. It reports whether both contents are identical.
func runArtifactsStatus(id, path, version string) (identical bool, err error) {
	contents, err := loadArtifact(id, path, version)
	if err != nil {
		return false, err
	}
	status := contents.Status()
	var out bytes.Buffer
	internal.RenderStatus(status, &out)
	if _, err = os.Stdout.Write(out.Bytes()); err != nil {
		return false, err
	}
	printLineEndingNote(len(status.LineEndingsOnly))
	return status.Identical(), nil
}

// runArtifactsDiff prints the line differences between the tenant and the local
// content of the iFlow id. It reports whether both contents are identical.
func runArtifactsDiff(id, path, version string) (identical bool, err error) {
	contents, err := loadArtifact(id, path, version)
	if err != nil {
		return false, err
	}
	var out bytes.Buffer
	lineEndingFiles := internal.RenderDiff(contents, &out, useColors())
	if _, err = os.Stdout.Write(out.Bytes()); err != nil {
		return false, err
	}
	printLineEndingNote(lineEndingFiles)
	return contents.Status().Identical(), nil
}

// useColors reports whether stdout is a terminal and NO_COLOR is not set.
func useColors() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && enableColors()
}

// noTerminalHint is added to the errors raised when stdin is not a terminal:
// on Windows, Git Bash (mintty) is not one for inco.
func noTerminalHint(goos string) string {
	if goos == "windows" {
		return " (Git Bash is not a terminal for inco: use PowerShell or Windows Terminal, or the flag)"
	}
	return ""
}

func artifactTypeNames() []string {
	names := []string{}
	for _, kind := range internal.ArtifactTypes() {
		names = append(names, string(kind))
	}
	return names
}

// promoteRequest holds the arguments and flags of inco promote.
type promoteRequest struct {
	ids               []string
	selection         artifactSelection
	from, to, version string
	as, asPackage     string
	asPackageSet      bool
	deploy, force     bool
	backupDir         string
	timeout           time.Duration
}

// promoteIDs returns the iFlows to promote: the arguments, or the selection of
// the manifest. It reads the manifest only without arguments.
func promoteIDs(req promoteRequest) ([]string, error) {
	if len(req.ids) > 0 {
		if req.selection.selective() {
			return nil, errors.New("give iFlow IDs or --artifacts/--packages, not both")
		}
		return req.ids, nil
	}
	data, err := readManifest()
	if err != nil {
		return nil, fmt.Errorf("give iFlow IDs, or run in a project with %s: %w", configPath, err)
	}
	config, err := internal.LoadConfig(data)
	if err != nil {
		return nil, err
	}
	artifacts := config.Artifacts
	if req.selection.selective() {
		if artifacts, err = req.selection.selectArtifacts(artifacts); err != nil {
			return nil, err
		}
	}
	ids := make([]string, 0, len(artifacts))
	for _, a := range artifacts {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// runPromote checks the request before any request to a tenant, then promotes.
func runPromote(req promoteRequest) error {
	if profileFlag != "" {
		return errors.New("inco promote takes --from and --to, not --profile")
	}
	if req.from == "" || req.to == "" {
		return errors.New("--from and --to are required")
	}
	if req.asPackageSet && req.as == "" {
		return errors.New("--as-package requires --as")
	}
	if req.asPackageSet {
		if err := internal.ValidatePackageID(req.asPackage); err != nil {
			return err
		}
	}
	ids, err := promoteIDs(req)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil
	}
	if req.version != "" && len(ids) != 1 {
		return fmt.Errorf("--version needs exactly one iFlow, got %d", len(ids))
	}
	if req.as != "" && len(ids) != 1 {
		return fmt.Errorf("--as needs exactly one iFlow, got %d", len(ids))
	}
	targetIDs := ids
	if req.as != "" {
		targetIDs = []string{req.as}
	}
	if err := internal.ValidatePromoteTargetPath(req.to, targetIDs); err != nil {
		return err
	}

	home, err := internal.ProfileHome(os.Getenv)
	if err != nil {
		return err
	}
	from, err := promoteConnection(req.from, "--from", home)
	if err != nil {
		return err
	}
	to, err := promoteConnection(req.to, "--to", home)
	if err != nil {
		return err
	}
	if strings.TrimRight(from.APIURL, "/") == strings.TrimRight(to.APIURL, "/") {
		if req.as == "" {
			return fmt.Errorf("%s and %s are the same tenant (%s): give --as <new ID> to promote a copy within it", req.from, req.to, to.APIURL)
		}
		if req.as == ids[0] {
			return fmt.Errorf("--as %s is the source iFlow on the same tenant: give another ID", req.as)
		}
	}

	backupDir := req.backupDir
	if backupDir == "" {
		backupDir = filepath.Join(home, "backups")
	}
	source := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, from.TokenURL, from.APIURL, from.ClientID, from.ClientSecret)
	target := source
	if req.from != req.to {
		target = internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, to.TokenURL, to.APIURL, to.ClientID, to.ClientSecret)
	}
	_, err = internal.PromoteArtifacts(source, target, ids, internal.PromoteOptions{
		From: req.from, To: req.to, Version: req.version, AsID: req.as, AsPackage: req.asPackage,
		Deploy: req.deploy, Force: req.force, BackupDir: backupDir, Timeout: req.timeout,
	}, os.Stdout)
	return err
}

// promoteConnection reads the connection of profile name, given with flag.
func promoteConnection(name, flag, home string) (internal.Connection, error) {
	conn, err := internal.ResolveConnection(name, os.Getenv, home, internal.Config{})
	if errors.Is(err, internal.ErrUnknownProfile) {
		return internal.Connection{}, fmt.Errorf("%w %q (from %s): see inco profile list", internal.ErrUnknownProfile, name, flag)
	}
	return conn, err
}

type revertRequest struct {
	id, backup        string
	list, deploy, yes bool
	backupDir         string
	timeout           time.Duration
}

// runArtifactsRevert restores a backup of an iFlow on the tenant of the
// selected profile, after a confirmation read from stdin.
func runArtifactsRevert(req revertRequest) error {
	return revertWith(req, os.Stdin, term.IsTerminal(int(os.Stdin.Fd())), os.Stdout, os.Stderr)
}

func revertWith(req revertRequest, stdin io.Reader, interactive bool, stdout, stderr io.Writer) error {
	if err := internal.ValidateArtifactID(req.id); err != nil {
		return err
	}
	home, err := profileHome()
	if err != nil {
		return err
	}
	conn, err := internal.ResolveConnection(profileFlag, os.Getenv, home, internal.Config{})
	if err != nil {
		return err
	}
	if conn.Profile == "" {
		return errors.New("select a profile with --profile, " + internal.EnvIncoProfile + " or inco profile use: backups are kept per profile")
	}
	backupDir := req.backupDir
	if backupDir == "" {
		backupDir = filepath.Join(home, "backups")
	}
	opts := internal.RevertOptions{Profile: conn.Profile, ID: req.id, Backup: req.backup, Deploy: req.deploy,
		BackupDir: backupDir, Timeout: req.timeout}

	if req.list {
		if err := internal.ValidatePromoteTargetPath(opts.Profile, []string{opts.ID}); err != nil {
			return err
		}
		entries, err := internal.ListBackups(opts.Dir(), opts.ID)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return fmt.Errorf("%w of %s for profile %s in %s", internal.ErrNoBackup, opts.ID, opts.Profile, opts.Dir())
		}
		var out bytes.Buffer
		if err := internal.RenderBackups(entries, &out); err != nil {
			return err
		}
		_, err = stdout.Write(out.Bytes())
		return err
	}

	backup, err := internal.SelectBackup(opts)
	if err != nil {
		return err
	}
	if !req.yes && !interactive {
		return fmt.Errorf("stdin is not a terminal: give --yes to restore without confirmation%s", noTerminalHint(runtime.GOOS))
	}
	client := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, conn.TokenURL, conn.APIURL, conn.ClientID, conn.ClientSecret)
	plan, err := internal.PrepareRevert(client, backup, opts)
	if err != nil {
		return err
	}
	if plan.AlreadyRestored {
		_, err := fmt.Fprintln(stdout, plan.AlreadyRestoredMessage(opts))
		return err
	}
	fmt.Fprint(stderr, plan.Summary(opts))
	if !req.yes {
		ok, err := confirm(stdin, stderr, "Restore it? [y/N] ")
		if err != nil {
			return err
		}
		if !ok {
			_, err := fmt.Fprintln(stdout, "Revert cancelled: nothing changed.")
			return err
		}
	}
	line, err := internal.ApplyRevert(client, plan, opts)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, line)
	return err
}

// confirm asks question on w and reads the answer: only y or yes accept.
func confirm(r io.Reader, w io.Writer, question string) (bool, error) {
	fmt.Fprint(w, question)
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

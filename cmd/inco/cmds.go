package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/itevia/inco/internal"
)

const (
	// Env variables to access CPI
	ENV_CPI_USER      = "CPI_CLIENT_ID"
	ENV_CPI_PASSWORD  = "CPI_CLIENT_SECRET"
	ENV_CPI_TOKEN_URL = "CPI_TOKEN_URL"
	ENV_CPI_API_URL   = "CPI_API_URL"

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

// loadConfigWithEnv reads the manifest and completes it with CPI env variables.
func loadConfigWithEnv() (config internal.Config, clientID, clientSecret string, err error) {
	cfgBytes, err := readManifest()
	if err != nil {
		return internal.Config{}, "", "", err
	}
	if config, err = internal.LoadConfig(cfgBytes); err != nil {
		return internal.Config{}, "", "", err
	}
	if config.IntegrationSuiteTokenURL == "" {
		config.IntegrationSuiteTokenURL = os.Getenv(ENV_CPI_TOKEN_URL)
	}
	if config.IntegrationSuiteAPIURL == "" {
		config.IntegrationSuiteAPIURL = os.Getenv(ENV_CPI_API_URL)
	}
	return config, os.Getenv(ENV_CPI_USER), os.Getenv(ENV_CPI_PASSWORD), nil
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
	return internal.ProjectStatusExit(entries), nil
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
	if config.IntegrationSuiteTokenURL == "" {
		config.IntegrationSuiteTokenURL = os.Getenv(ENV_CPI_TOKEN_URL)
	}
	if config.IntegrationSuiteAPIURL == "" {
		config.IntegrationSuiteAPIURL = os.Getenv(ENV_CPI_API_URL)
	}
	if config.IntegrationSuiteTokenURL == "" {
		return internal.Config{}, "", "", fmt.Errorf("no token URL: set %s or tokenURL in %s", ENV_CPI_TOKEN_URL, configPath)
	}
	if config.IntegrationSuiteAPIURL == "" {
		return internal.Config{}, "", "", fmt.Errorf("no API URL: set %s or url in %s", ENV_CPI_API_URL, configPath)
	}
	return config, os.Getenv(ENV_CPI_USER), os.Getenv(ENV_CPI_PASSWORD), nil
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

// runConfigValidate checks the manifest of the current folder offline and
// prints the findings. It returns 1 when the manifest holds an error.
func runConfigValidate() (int, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return 0, err
	}
	validation := internal.ValidateManifest(data)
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
		settings := map[string]string{}
		for _, name := range []string{ENV_CPI_TOKEN_URL, ENV_CPI_API_URL, ENV_CPI_USER, ENV_CPI_PASSWORD} {
			settings[name] = os.Getenv(name)
			if settings[name] == "" {
				return fmt.Errorf("%s is not set: inco init --packages reads the tenant with the CPI_* variables", name)
			}
		}
		client := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout},
			settings[ENV_CPI_TOKEN_URL], settings[ENV_CPI_API_URL], settings[ENV_CPI_USER], settings[ENV_CPI_PASSWORD])
		var err error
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
	if len(packageIDs) == 0 {
		fmt.Printf("created %s with no artifact\n", configPath)
		return nil
	}
	fmt.Printf("created %s with %d %s from %d %s\n", configPath,
		len(iflows), plural(len(iflows), "iFlow", "iFlows"), len(packageIDs), plural(len(packageIDs), "package", "packages"))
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
	_, err = os.Stdout.Write(out.Bytes())
	return status.Identical(), err
}

// runArtifactsDiff prints the line differences between the tenant and the local
// content of the iFlow id. It reports whether both contents are identical.
func runArtifactsDiff(id, path, version string) (identical bool, err error) {
	contents, err := loadArtifact(id, path, version)
	if err != nil {
		return false, err
	}
	var out bytes.Buffer
	internal.RenderDiff(contents, &out, useColors())
	_, err = os.Stdout.Write(out.Bytes())
	return contents.Status().Identical(), err
}

// useColors reports whether stdout is a terminal and NO_COLOR is not set.
func useColors() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func artifactTypeNames() []string {
	names := []string{}
	for _, kind := range internal.ArtifactTypes() {
		names = append(names, string(kind))
	}
	return names
}

package internal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	bundleSymbolicNameKey = "Bundle-SymbolicName:"
	manifestLineMax       = 72

	// E2EContractPath is the contract file for the test runner, relative to the project root.
	E2EContractPath = "build/e2e/deployment.json"
)

var (
	ErrNoSymbolicName    = errors.New("no Bundle-SymbolicName in manifest")
	ErrDeploymentTimeout = errors.New("deployment not started before the timeout")
	ErrDeploymentFailed  = errors.New("deployment error")
	ErrUnknownParameter  = errors.New("parameter not externalized in the iFlow")
)

// pollInterval is the wait between two reads of the runtime state or of the endpoints.
var pollInterval = 5 * time.Second

// endpointsWait is how long to wait, after STARTED, for the tenant to list the
// iFlow's endpoints. They appear a few seconds after the start; an iFlow
// without HTTP sender never gets any, so an empty list is accepted after it.
var endpointsWait = 60 * time.Second

// E2EContract is the content of the contract file.
type E2EContract struct {
	Deployments []E2EDeployed `json:"deployments"`
}

// E2EDeployed is one deployed iFlow in the contract file. Suite is SuiteMock
// or SuiteLive; an empty Suite, from a contract written before suites, means
// SuiteMock.
type E2EDeployed struct {
	ID          string    `json:"id"`
	Package     string    `json:"package"`
	Suite       string    `json:"suite"`
	Source      E2ESource `json:"source"`
	Fingerprint string    `json:"fingerprint"`
	Endpoints   []string  `json:"endpoints"`
}

// E2ESource is the entry whose local folder was deployed.
type E2ESource struct {
	ID      string `json:"id"`
	Package string `json:"package"`
}

// E2EKind is how an end-to-end deployment is made from its entry.
type E2EKind string

const (
	// E2EKindMock deploys a purpose: e2e entry under its own ID (suite mock).
	E2EKindMock E2EKind = "mock"
	// E2EKindCopy deploys a copy of an entry (suite of the copy).
	E2EKindCopy E2EKind = "copy"
	// E2EKindLive deploys the original of an e2e_live entry under its own ID (suite live).
	E2EKindLive E2EKind = "live"
)

// Suite is the end-to-end suite of the deployment kind, for a mock or a live
// original. The suite of a copy is its own: see E2EPlanned.Suite.
func (k E2EKind) Suite() string {
	if k == E2EKindLive {
		return SuiteLive
	}
	return SuiteMock
}

// E2EPlanned is one deployment `inco e2e deploy` makes from an entry. Copy is
// the copy deployed for E2EKindCopy, nil otherwise. An entry gives one
// deployment per copy, plus one for its original with e2e_live.
type E2EPlanned struct {
	Artifact Artifact
	Kind     E2EKind
	Copy     *E2ECopy
}

// ID is the ID of the deployed iFlow: the copy's ID for a copy, the entry's ID otherwise.
func (d E2EPlanned) ID() string {
	if d.Kind == E2EKindCopy && d.Copy != nil && d.Copy.ID != "" {
		return d.Copy.ID
	}
	return d.Artifact.ID
}

// Suite is the end-to-end suite of the deployment: the copy's suite for a
// copy, the kind's suite otherwise.
func (d E2EPlanned) Suite() string {
	if d.Kind == E2EKindCopy && d.Copy != nil {
		return d.Copy.SuiteOrDefault()
	}
	return d.Kind.Suite()
}

// SelectE2E returns the deployments `inco e2e deploy` makes for the given
// suites, in processing order: the entries with a purpose (mocks), then the
// mock copies, then the live group, each group in declaration order. In the
// live group an entry contributes its live copies, or else its original when
// it has e2e_live. Other entries are left out. Invalid entries are planned as
// declared: each of their deployments then fails validation.
func SelectE2E(artifacts []Artifact, suites []string) []E2EPlanned {
	var mocks, copies, lives []E2EPlanned
	for _, a := range artifacts {
		if a.Purpose != "" {
			mocks = append(mocks, E2EPlanned{Artifact: a, Kind: E2EKindMock})
			if a.E2ELive {
				lives = append(lives, E2EPlanned{Artifact: a, Kind: E2EKindLive})
			}
			continue
		}
		hasLiveCopy := false
		for i := range a.E2E {
			planned := E2EPlanned{Artifact: a, Kind: E2EKindCopy, Copy: &a.E2E[i]}
			if planned.Suite() == SuiteLive {
				hasLiveCopy = true
				lives = append(lives, planned)
			} else {
				copies = append(copies, planned)
			}
		}
		if a.E2ELive && !hasLiveCopy {
			lives = append(lives, E2EPlanned{Artifact: a, Kind: E2EKindLive})
		}
	}
	var selected []E2EPlanned
	for _, d := range append(append(mocks, copies...), lives...) {
		if containsSuite(suites, d.Suite()) {
			selected = append(selected, d)
		}
	}
	return selected
}

func containsSuite(suites []string, suite string) bool {
	for _, s := range suites {
		if s == suite {
			return true
		}
	}
	return false
}

// DeployE2E deploys the end-to-end iFlows of the given suites declared in
// artifacts (see SelectE2E) and updates rootDir/build/e2e/deployment.json.
// Before contacting the tenant, the contract keeps only the entries of the
// other suites (and is deleted if none remain), so that a failed run never
// leaves an entry of a suite it was redeploying. When all deployments
// succeed, their entries are added. Each deployment is processed even if
// others fail. With nothing selected, the contract is left untouched.
func DeployE2E(client IE2EDeployer, rootDir string, artifacts []Artifact, suites []string, timeout time.Duration) error {
	selected := SelectE2E(artifacts, suites)
	if len(selected) == 0 {
		return nil
	}
	contractPath := filepath.Join(rootDir, filepath.FromSlash(E2EContractPath))
	kept := keptDeployments(readContract(contractPath), suites)
	if err := saveContract(contractPath, kept, false); err != nil {
		return err
	}
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}
	if err := client.FetchCSRFToken(); err != nil {
		return fmt.Errorf("FetchCSRFToken: %w", err)
	}

	var deployments []E2EDeployed
	failed := false
	for _, planned := range selected {
		var deployed E2EDeployed
		var err error
		switch planned.Kind {
		case E2EKindCopy:
			deployed, err = deployE2ECopy(client, rootDir, planned.Artifact, planned.Copy, timeout)
		default:
			deployed, err = deployE2EOriginal(client, rootDir, planned.Artifact, planned.Kind.Suite(), timeout)
		}
		if err != nil {
			fmt.Printf("FAILURE deploying %s, %v\n", planned.ID(), err)
			failed = true
			continue
		}
		fmt.Printf("SUCCESS deploying %s in %s from %s\n", deployed.ID, deployed.Package, ArtifactDir(rootDir, planned.Artifact))
		deployments = append(deployments, deployed)
	}
	if failed {
		return fmt.Errorf("some end-to-end deployments failed, %s not updated for suite %s", E2EContractPath, strings.Join(suites, ", "))
	}
	return saveContract(contractPath, append(kept, deployments...), true)
}

// readContract returns the deployments of the contract at path. A missing or
// unreadable file, or one that is not a contract, has no deployment. An
// empty suite is read as SuiteMock.
func readContract(path string) []E2EDeployed {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var contract E2EContract
	if err := json.Unmarshal(data, &contract); err != nil {
		return nil
	}
	for i := range contract.Deployments {
		if contract.Deployments[i].Suite == "" {
			contract.Deployments[i].Suite = SuiteMock
		}
	}
	return contract.Deployments
}

// keptDeployments returns the deployments that are not in the given suites.
func keptDeployments(deployments []E2EDeployed, suites []string) []E2EDeployed {
	kept := []E2EDeployed{}
	for _, d := range deployments {
		if !containsSuite(suites, d.Suite) {
			kept = append(kept, d)
		}
	}
	return kept
}

// saveContract writes deployments to path, ordered by suite (mock, then live)
// and keeping their order within a suite, or deletes the file when there is
// none. announce prints where the contract was written.
func saveContract(path string, deployments []E2EDeployed, announce bool) error {
	if len(deployments) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", path, err)
		}
		return nil
	}
	sorted := append([]E2EDeployed{}, deployments...)
	sort.SliceStable(sorted, func(i, j int) bool { return suiteRank(sorted[i].Suite) < suiteRank(sorted[j].Suite) })
	return writeContract(path, E2EContract{Deployments: sorted}, announce)
}

func suiteRank(suite string) int {
	for i, s := range Suites {
		if s == suite {
			return i
		}
	}
	return len(Suites)
}

// deployE2EOriginal sends the local folder to the draft of the existing iFlow
// (like push, never creating it), then deploys it under its own ID, without
// setting any parameter. It serves mocks (suite mock) and live originals
// (suite live).
func deployE2EOriginal(client IE2EDeployer, rootDir string, artifact Artifact, suite string, timeout time.Duration) (E2EDeployed, error) {
	if err := artifact.ValidateE2E(); err != nil {
		return E2EDeployed{}, err
	}
	dir := ArtifactDir(rootDir, artifact)
	content, err := zipDir(dir)
	if err != nil {
		return E2EDeployed{}, err
	}
	fingerprint, err := fingerprintDir(dir)
	if err != nil {
		return E2EDeployed{}, err
	}
	if err := client.UploadArtifact(artifact, artifactName(dir, artifact.ID), content); err != nil {
		return E2EDeployed{}, fmt.Errorf("upload: %w", err)
	}
	endpoints, err := deployAndWait(client, artifact.ID, timeout)
	if err != nil {
		return E2EDeployed{}, err
	}
	return E2EDeployed{
		ID:          artifact.ID,
		Package:     artifact.Package,
		Suite:       suite,
		Source:      E2ESource{ID: artifact.ID, Package: artifact.Package},
		Fingerprint: fingerprint,
		Endpoints:   endpoints,
	}, nil
}

// deployE2ECopy creates or updates the copy c of artifact from the local
// folder of the original, sets the copy's parameters, then deploys it, in the
// copy's suite. The original iFlow on the tenant is never read or changed.
func deployE2ECopy(client IE2EDeployer, rootDir string, artifact Artifact, c *E2ECopy, timeout time.Duration) (E2EDeployed, error) {
	if err := artifact.ValidateE2E(); err != nil {
		return E2EDeployed{}, err
	}
	if c == nil {
		return E2EDeployed{}, fmt.Errorf("%w: no copy to deploy for %s", ErrInvalidArtifact, artifact.ID)
	}
	copyID, copyPackage := c.ID, c.Package
	dir := ArtifactDir(rootDir, artifact)
	content, err := zipCopy(dir, copyID)
	if err != nil {
		return E2EDeployed{}, err
	}
	fingerprint, err := fingerprintDir(dir)
	if err != nil {
		return E2EDeployed{}, err
	}

	exists, err := client.ArtifactExists(copyID)
	if err != nil {
		return E2EDeployed{}, fmt.Errorf("reading %s: %w", copyID, err)
	}
	if exists {
		copyArtifact := Artifact{ID: copyID, Package: copyPackage, Version: "active"}
		if err := client.UploadArtifact(copyArtifact, copyID, content); err != nil {
			return E2EDeployed{}, fmt.Errorf("upload: %w", err)
		}
	} else if err := client.CreateArtifact(copyID, copyID, copyPackage, content); err != nil {
		return E2EDeployed{}, fmt.Errorf("create: %w", err)
	}

	if err := setParameters(client, copyID, c.Parameters); err != nil {
		return E2EDeployed{}, err
	}
	endpoints, err := deployAndWait(client, copyID, timeout)
	if err != nil {
		return E2EDeployed{}, err
	}
	return E2EDeployed{
		ID:          copyID,
		Package:     copyPackage,
		Suite:       c.SuiteOrDefault(),
		Source:      E2ESource{ID: artifact.ID, Package: artifact.Package},
		Fingerprint: fingerprint,
		Endpoints:   endpoints,
	}, nil
}

// setParameters checks that every parameter is externalized in id, then sets
// each value with the DataType read from the tenant, in key order.
func setParameters(client IE2EDeployer, id string, parameters map[string]string) error {
	if len(parameters) == 0 {
		return nil
	}
	configurations, err := client.ListConfigurations(id, activeVersion)
	if err != nil {
		return fmt.Errorf("reading parameters of %s: %w", id, err)
	}
	dataTypes := map[string]string{}
	for _, c := range configurations {
		dataTypes[c.Key] = c.DataType
	}
	keys := make([]string, 0, len(parameters))
	var unknown []string
	for key := range parameters {
		keys = append(keys, key)
		if _, ok := dataTypes[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(keys)
	sort.Strings(unknown)
	if len(unknown) > 0 {
		return fmt.Errorf("%w %s: %s", ErrUnknownParameter, id, strings.Join(unknown, ", "))
	}
	for _, key := range keys {
		configuration := Configuration{Key: key, Value: parameters[key], DataType: dataTypes[key]}
		if err := client.SetConfiguration(id, configuration); err != nil {
			return fmt.Errorf("setting parameter %s: %w", key, err)
		}
	}
	return nil
}

// deployAndWait deploys id, waits until it is started, and returns its endpoints.
func deployAndWait(client IE2EDeployer, id string, timeout time.Duration) ([]string, error) {
	previous, deployed, err := client.RuntimeArtifact(id)
	if err != nil {
		return nil, fmt.Errorf("reading runtime state of %s: %w", id, err)
	}
	if err := client.DeployArtifact(id); err != nil {
		return nil, fmt.Errorf("deploy: %w", err)
	}
	if err := waitForRuntime(client, id, previous.DeployedOn, deployed, timeout); err != nil {
		return nil, err
	}
	return waitForEndpoints(client, id)
}

// waitForEndpoints reads the endpoints of id until the tenant lists at least
// one, or until endpointsWait has elapsed (then the list is empty).
func waitForEndpoints(client IE2EDeployer, id string) ([]string, error) {
	deadline := time.Now().Add(endpointsWait)
	for {
		endpoints, err := client.ServiceEndpoints(id)
		if err != nil {
			return nil, fmt.Errorf("reading endpoints of %s: %w", id, err)
		}
		if len(endpoints) > 0 || !time.Now().Before(deadline) {
			urls := make([]string, 0, len(endpoints))
			for _, endpoint := range endpoints {
				urls = append(urls, endpoint.URL)
			}
			return urls, nil
		}
		time.Sleep(pollInterval)
	}
}

// waitForRuntime polls the runtime state of id until the deployment just
// requested is STARTED or in ERROR. A state is from this deployment when
// DeployedOn differs from the one read before the request (any state counts
// when the iFlow was not deployed before). Comparing DeployedOn values, and
// not the local clock, avoids accepting the previous deployment's state.
func waitForRuntime(client IE2EDeployer, id, previousDeployedOn string, wasDeployed bool, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		runtime, found, err := client.RuntimeArtifact(id)
		if err != nil {
			return fmt.Errorf("reading runtime state of %s: %w", id, err)
		}
		if found && (!wasDeployed || runtime.DeployedOn != previousDeployedOn) {
			switch runtime.Status {
			case RuntimeStatusStarted:
				return nil
			case RuntimeStatusError:
				message, err := client.RuntimeErrorInformation(id)
				if err != nil {
					return fmt.Errorf("%w for %s, reading its error information: %w", ErrDeploymentFailed, id, err)
				}
				if message == "" {
					message = "no error information from the tenant"
				}
				return fmt.Errorf("%w for %s: %s", ErrDeploymentFailed, id, message)
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%w (%s) for %s", ErrDeploymentTimeout, timeout, id)
		}
		time.Sleep(pollInterval)
	}
}

// writeContract writes the contract as indented JSON, creating its folders.
func writeContract(path string, contract E2EContract, announce bool) error {
	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if announce {
		fmt.Printf("Contract written to %s\n", path)
	}
	return nil
}

// fingerprintDir returns the fingerprint of the regular files under dir. It is
// the SHA-256 of the output of `find . -type f | sort | xargs sha256sum`, with
// paths without "./".
func fingerprintDir(dir string) (string, error) {
	hashes, err := hashFiles(dir)
	if err != nil {
		return "", err
	}
	return fingerprintFiles(hashes), nil
}

// hashFiles returns the lowercase hex SHA-256 of the content of each regular
// file under dir, by '/'-separated path relative to dir.
func hashFiles(dir string) (map[string]string, error) {
	files, err := regularFiles(dir)
	if err != nil {
		return nil, fmt.Errorf("fingerprint of %s: %w", dir, err)
	}
	hashes := make(map[string]string, len(files))
	for _, rel := range files {
		sum, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("fingerprint of %s: %w", dir, err)
		}
		hashes[rel] = sum
	}
	return hashes, nil
}

// regularFiles returns the '/'-separated paths, relative to dir, of the regular
// files under dir.
func regularFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files, err
}

// fingerprintFiles returns the lowercase hex SHA-256 of the listing of hashes:
// one "<sha256 of content>  <relative path>\n" line per file, in lexical order
// of the path.
func fingerprintFiles(hashes map[string]string) string {
	listing := sha256.New()
	for _, rel := range slices.Sorted(maps.Keys(hashes)) {
		fmt.Fprintf(listing, "%s  %s\n", hashes[rel], rel)
	}
	return hex.EncodeToString(listing.Sum(nil))
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// zipCopy zips the iFlow folder dir like zipDir, with the Bundle-SymbolicName
// of META-INF/MANIFEST.MF replaced by id. Every other file is unchanged.
func zipCopy(dir, id string) ([]byte, error) {
	manifest, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(manifestPath)))
	if err != nil {
		return nil, fmt.Errorf("copy manifest: %w", err)
	}
	rewritten, err := replaceSymbolicName(manifest, id)
	if err != nil {
		return nil, fmt.Errorf("%s in %s: %w", manifestPath, dir, err)
	}
	return zipDirWithOverrides(dir, map[string][]byte{manifestPath: rewritten})
}

// replaceSymbolicName replaces the value of the Bundle-SymbolicName header of
// a jar manifest by id. Directives after the value (such as
// "; singleton:=true") are kept. The header may span continuation lines; the
// new header is wrapped at 72 bytes per line, as jar manifests require. The
// line ending of the manifest is kept, and every other header is unchanged.
func replaceSymbolicName(manifest []byte, id string) ([]byte, error) {
	out, found := replaceManifestHeader(manifest, bundleSymbolicNameKey, id, true)
	if !found {
		return nil, ErrNoSymbolicName
	}
	return out, nil
}

// replaceManifestHeader replaces the value of the header key (such as
// "Bundle-Name:") by value, keeping the directives after ';' when
// keepDirectives is set. It reports false when the header is absent.
func replaceManifestHeader(manifest []byte, key, value string, keepDirectives bool) ([]byte, bool) {
	eol := "\n"
	if bytes.Contains(manifest, []byte("\r\n")) {
		eol = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(manifest), "\r\n", "\n"), "\n")

	var out []string
	found := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if found || !strings.HasPrefix(line, key) {
			out = append(out, line)
			continue
		}
		found = true
		var current strings.Builder
		current.WriteString(strings.TrimPrefix(line, key))
		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
			i++
			current.WriteString(lines[i][1:])
		}
		directives := ""
		if _, after, ok := strings.Cut(current.String(), ";"); ok && keepDirectives {
			directives = ";" + after
		}
		out = append(out, wrapManifestHeader(key+" "+value+directives)...)
	}
	if !found {
		return manifest, false
	}
	return []byte(strings.Join(out, eol)), true
}

// wrapManifestHeader splits a header into a first line of at most 72 bytes
// and continuation lines of a space plus at most 71 bytes.
func wrapManifestHeader(header string) []string {
	if len(header) <= manifestLineMax {
		return []string{header}
	}
	lines := []string{header[:manifestLineMax]}
	for rest := header[manifestLineMax:]; rest != ""; {
		n := min(len(rest), manifestLineMax-1)
		lines = append(lines, " "+rest[:n])
		rest = rest[n:]
	}
	return lines
}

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
	"os"
	"path/filepath"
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

// E2EDeployed is one deployed iFlow in the contract file.
type E2EDeployed struct {
	ID          string    `json:"id"`
	Package     string    `json:"package"`
	Source      E2ESource `json:"source"`
	Fingerprint string    `json:"fingerprint"`
	Endpoints   []string  `json:"endpoints"`
}

// E2ESource is the entry whose local folder was deployed.
type E2ESource struct {
	ID      string `json:"id"`
	Package string `json:"package"`
}

// SelectE2E returns the entries `inco e2e deploy` processes, in processing
// order: the entries with a purpose (mocks) first, then the entries with an
// e2e block, each group in declaration order. Other entries are left out.
func SelectE2E(artifacts []Artifact) []Artifact {
	var mocks, copies []Artifact
	for _, a := range artifacts {
		switch {
		case a.Purpose != "":
			mocks = append(mocks, a)
		case a.E2E != nil:
			copies = append(copies, a)
		}
	}
	return append(mocks, copies...)
}

// DeployE2E deploys the end-to-end iFlows declared in artifacts (see
// SelectE2E) and writes rootDir/build/e2e/deployment.json when all of them
// succeed. The contract file is deleted first, so that a failed run never
// leaves one behind. Each entry is processed even if others fail.
func DeployE2E(client IE2EDeployer, rootDir string, artifacts []Artifact, timeout time.Duration) error {
	selected := SelectE2E(artifacts)
	if len(selected) == 0 {
		return nil
	}
	contractPath := filepath.Join(rootDir, filepath.FromSlash(E2EContractPath))
	if err := os.Remove(contractPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", contractPath, err)
	}
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}
	if err := client.FetchCSRFToken(); err != nil {
		return fmt.Errorf("FetchCSRFToken: %w", err)
	}

	contract := E2EContract{Deployments: []E2EDeployed{}}
	failed := false
	for _, artifact := range selected {
		var deployed E2EDeployed
		var err error
		if artifact.Purpose != "" {
			deployed, err = deployE2EMock(client, rootDir, artifact, timeout)
		} else {
			deployed, err = deployE2ECopy(client, rootDir, artifact, timeout)
		}
		if err != nil {
			fmt.Printf("FAILURE deploying %s, %v\n", e2eDeployedID(artifact), err)
			failed = true
			continue
		}
		fmt.Printf("SUCCESS deploying %s in %s from %s\n", deployed.ID, deployed.Package, ArtifactDir(rootDir, artifact))
		contract.Deployments = append(contract.Deployments, deployed)
	}
	if failed {
		return fmt.Errorf("some end-to-end deployments failed, %s not written", E2EContractPath)
	}
	return writeContract(contractPath, contract)
}

// e2eDeployedID is the ID of the iFlow deployed for the entry: e2e.id for a copy.
func e2eDeployedID(a Artifact) string {
	if a.Purpose == "" && a.E2E != nil && a.E2E.ID != "" {
		return a.E2E.ID
	}
	return a.ID
}

// deployE2EMock sends the local folder to the draft of the existing iFlow
// (like push, never creating it), then deploys it.
func deployE2EMock(client IE2EDeployer, rootDir string, artifact Artifact, timeout time.Duration) (E2EDeployed, error) {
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
		Source:      E2ESource{ID: artifact.ID, Package: artifact.Package},
		Fingerprint: fingerprint,
		Endpoints:   endpoints,
	}, nil
}

// deployE2ECopy creates or updates the copy e2e.id from the local folder of
// the original, sets its parameters, then deploys it. The original iFlow on
// the tenant is never read or changed.
func deployE2ECopy(client IE2EDeployer, rootDir string, artifact Artifact, timeout time.Duration) (E2EDeployed, error) {
	if err := artifact.ValidateE2E(); err != nil {
		return E2EDeployed{}, err
	}
	copyID, copyPackage := artifact.E2E.ID, artifact.E2E.Package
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

	if err := setParameters(client, copyID, artifact.E2E.Parameters); err != nil {
		return E2EDeployed{}, err
	}
	endpoints, err := deployAndWait(client, copyID, timeout)
	if err != nil {
		return E2EDeployed{}, err
	}
	return E2EDeployed{
		ID:          copyID,
		Package:     copyPackage,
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
	configurations, err := client.ListConfigurations(id)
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
			return endpoints, nil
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
func writeContract(path string, contract E2EContract) error {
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
	fmt.Printf("Contract written to %s\n", path)
	return nil
}

// fingerprintDir returns the lowercase hex SHA-256 of the listing of the
// regular files under dir: one "<sha256 of content>  <relative path>\n" line
// per file, in lexical order of the '/'-separated relative path. It is the
// output of `find . -type f | sort | xargs sha256sum`, with paths without "./".
func fingerprintDir(dir string) (string, error) {
	var paths []string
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
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("fingerprint of %s: %w", dir, err)
	}
	sort.Strings(paths)

	listing := sha256.New()
	for _, rel := range paths {
		sum, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", fmt.Errorf("fingerprint of %s: %w", dir, err)
		}
		fmt.Fprintf(listing, "%s  %s\n", sum, rel)
	}
	return hex.EncodeToString(listing.Sum(nil)), nil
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
	eol := "\n"
	if bytes.Contains(manifest, []byte("\r\n")) {
		eol = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(manifest), "\r\n", "\n"), "\n")

	var out []string
	found := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if found || !strings.HasPrefix(line, bundleSymbolicNameKey) {
			out = append(out, line)
			continue
		}
		found = true
		var value strings.Builder
		value.WriteString(strings.TrimPrefix(line, bundleSymbolicNameKey))
		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
			i++
			value.WriteString(lines[i][1:])
		}
		directives := ""
		if _, after, ok := strings.Cut(value.String(), ";"); ok {
			directives = ";" + after
		}
		out = append(out, wrapManifestHeader(bundleSymbolicNameKey+" "+id+directives)...)
	}
	if !found {
		return nil, ErrNoSymbolicName
	}
	return []byte(strings.Join(out, eol)), nil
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

package internal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type runtimeStep struct {
	runtime RuntimeArtifact
	found   bool
}

func notDeployed() runtimeStep { return runtimeStep{} }
func state(status, deployedOn string) runtimeStep {
	return runtimeStep{runtime: RuntimeArtifact{Status: status, DeployedOn: deployedOn}, found: true}
}

// fakeTenant is an IE2EDeployer that records every call as "<call> <id> [details]".
type fakeTenant struct {
	tokenErr, csrfErr error
	existing          map[string]bool
	uploadErr         map[string]error
	createErr         map[string]error
	deployErr         map[string]error
	configurations    map[string][]Configuration
	runtime           map[string][]runtimeStep // popped one per call, the last one repeats
	errorInfo         map[string]string
	endpoints         map[string][]string
	endpointsDelay    map[string]int // number of empty answers before endpoints are listed

	calls    []string
	contents map[string][]byte
	names    map[string]string
	set      map[string][]Configuration
}

func newFakeTenant() *fakeTenant {
	return &fakeTenant{
		existing: map[string]bool{}, uploadErr: map[string]error{}, createErr: map[string]error{}, deployErr: map[string]error{},
		configurations: map[string][]Configuration{}, runtime: map[string][]runtimeStep{}, errorInfo: map[string]string{},
		endpoints: map[string][]string{}, endpointsDelay: map[string]int{}, contents: map[string][]byte{}, names: map[string]string{}, set: map[string][]Configuration{},
	}
}

// deploysOK makes id start on its next deployment, as a first deployment.
func (f *fakeTenant) deploysOK(id string) {
	f.runtime[id] = []runtimeStep{notDeployed(), state(RuntimeStatusStarting, "t1"), state(RuntimeStatusStarted, "t1")}
}

func (f *fakeTenant) RequestToken() error {
	f.calls = append(f.calls, "token")
	return f.tokenErr
}

func (f *fakeTenant) FetchCSRFToken() error {
	f.calls = append(f.calls, "csrf")
	return f.csrfErr
}

func (f *fakeTenant) ArtifactExists(id string) (bool, error) {
	f.calls = append(f.calls, "exists "+id)
	return f.existing[id], nil
}

func (f *fakeTenant) CreateArtifact(id, name, packageID string, content []byte) error {
	f.calls = append(f.calls, fmt.Sprintf("create %s %s", id, packageID))
	f.contents[id], f.names[id] = content, name
	return f.createErr[id]
}

func (f *fakeTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	f.calls = append(f.calls, "upload "+artifact.ID)
	f.contents[artifact.ID], f.names[artifact.ID] = content, name
	return f.uploadErr[artifact.ID]
}

func (f *fakeTenant) ListConfigurations(id, version string) ([]Configuration, error) {
	f.calls = append(f.calls, "configurations "+id)
	return f.configurations[id], nil
}

func (f *fakeTenant) SetConfiguration(id string, c Configuration) error {
	f.calls = append(f.calls, fmt.Sprintf("set %s %s", id, c.Key))
	f.set[id] = append(f.set[id], c)
	return nil
}

func (f *fakeTenant) DeployArtifact(id string) error {
	f.calls = append(f.calls, "deploy "+id)
	return f.deployErr[id]
}

func (f *fakeTenant) RuntimeArtifact(id string) (RuntimeArtifact, bool, error) {
	f.calls = append(f.calls, "runtime "+id)
	steps := f.runtime[id]
	if len(steps) == 0 {
		return RuntimeArtifact{}, false, nil
	}
	step := steps[0]
	if len(steps) > 1 {
		f.runtime[id] = steps[1:]
	}
	return step.runtime, step.found, nil
}

func (f *fakeTenant) RuntimeErrorInformation(id string) (string, error) {
	f.calls = append(f.calls, "error "+id)
	return f.errorInfo[id], nil
}

func (f *fakeTenant) ServiceEndpoints(id string) ([]EntryPoint, error) {
	f.calls = append(f.calls, "endpoints "+id)
	if f.endpointsDelay[id] > 0 {
		f.endpointsDelay[id]--
		return []EntryPoint{}, nil
	}
	entryPoints := []EntryPoint{}
	for _, url := range f.endpoints[id] {
		entryPoints = append(entryPoints, EntryPoint{Protocol: "REST", URL: url})
	}
	return entryPoints, nil
}

// callsMatching returns the recorded calls that start with prefix.
func (f *fakeTenant) callsMatching(prefix string) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func fastPolling(t *testing.T) {
	t.Helper()
	previousPoll, previousEndpoints := pollInterval, endpointsWait
	pollInterval = time.Millisecond
	endpointsWait = 20 * time.Millisecond
	t.Cleanup(func() { pollInterval, endpointsWait = previousPoll, previousEndpoints })
}

// writeIflow creates packages/<pkg>/<id>/ with a manifest naming id.
func writeIflow(t *testing.T, root, pkg, id string) string {
	t.Helper()
	dir := filepath.Join(root, "packages", pkg, id)
	writeFiles(t, dir, map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0\nBundle-Name: " + id + "\nBundle-SymbolicName: " + id + "; singleton:=true\n",
		"src/main/resources/script/script1.groovy": "println '" + id + "'",
	})
	return dir
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = stdout }()
	run()
	require.NoError(t, writer.Close())
	out, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(out)
}

var (
	mockEntry = Artifact{ID: "MyMock", Package: "MyPackageE2E", Version: "active", Purpose: PurposeE2E}
	copyEntry = Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: E2ECopies{{ID: "MyIflow_E2E", Package: "MyPackageE2E"}}}
	liveEntry = Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2ELive: true}
	// copyAndLiveEntry has a copy in the mock suite and its original in the live suite.
	copyAndLiveEntry = Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2ELive: true,
		E2E: E2ECopies{{ID: "MyIflow_E2E", Package: "MyPackageE2E", Parameters: map[string]string{"receiver_address": "https://mock.example/flows"}}}}
	// mockAndLiveCopiesEntry tests its live suite through a copy, and keeps its original untouched.
	mockAndLiveCopiesEntry = Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: E2ECopies{
		{ID: "MyIflow_E2E", Package: "MyPackageE2E", Parameters: map[string]string{"receiver_address": "https://mock.example/flows", "sender_path": "/e2e/orders"}},
		{ID: "MyIflow_Live", Package: "MyPackageE2E", Suite: SuiteLive, Parameters: map[string]string{"sender_path": "/live/orders"}},
	}}
)

// copyOf is the n-th copy of entry.
func copyOf(entry Artifact, n int) *E2ECopy {
	return &entry.E2E[n]
}

func TestWaitForRuntime(t *testing.T) {
	fastPolling(t)
	tests := []struct {
		name        string
		steps       []runtimeStep
		previous    string
		wasDeployed bool
		errorInfo   string
		timeout     time.Duration
		err         error
		errContains string
		polls       int
	}{
		{name: "Started", steps: []runtimeStep{state("STARTING", "t2"), state("STARTED", "t2")}, previous: "t1", wasDeployed: true, timeout: time.Second, polls: 2},
		{name: "NotFoundThenStarted", steps: []runtimeStep{notDeployed(), notDeployed(), state("STARTING", "t1"), state("STARTED", "t1")}, timeout: time.Second, polls: 4},
		{name: "OldStartedIgnored", steps: []runtimeStep{state("STARTED", "t1"), state("STARTED", "t1"), state("STARTED", "t2")}, previous: "t1", wasDeployed: true, timeout: time.Second, polls: 3},
		{name: "OldErrorIgnored", steps: []runtimeStep{state("ERROR", "t1"), state("STARTED", "t2")}, previous: "t1", wasDeployed: true, timeout: time.Second, polls: 2},
		{name: "Error", steps: []runtimeStep{state("STARTING", "t2"), state("ERROR", "t2")}, previous: "t1", wasDeployed: true, errorInfo: "Http Address '/api/mock1' already registered", timeout: time.Second,
			err: ErrDeploymentFailed, errContains: "Http Address '/api/mock1' already registered", polls: 2},
		{name: "ErrorWithoutInformation", steps: []runtimeStep{state("ERROR", "t1")}, timeout: time.Second,
			err: ErrDeploymentFailed, errContains: "no error information from the tenant", polls: 1},
		{name: "Timeout", steps: []runtimeStep{state("STARTING", "t2")}, previous: "t1", wasDeployed: true, timeout: 20 * time.Millisecond, err: ErrDeploymentTimeout},
		{name: "TimeoutOnOldStarted", steps: []runtimeStep{state("STARTED", "t1")}, previous: "t1", wasDeployed: true, timeout: 20 * time.Millisecond, err: ErrDeploymentTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tenant := newFakeTenant()
			tenant.runtime["X"] = tt.steps
			tenant.errorInfo["X"] = tt.errorInfo
			err := waitForRuntime(tenant, "X", tt.previous, tt.wasDeployed, tt.timeout)
			if tt.err == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.err)
				require.ErrorContains(t, err, tt.errContains)
			}
			if tt.polls > 0 {
				require.Len(t, tenant.callsMatching("runtime "), tt.polls)
			}
		})
	}
}

func TestDeployE2EOriginal(t *testing.T) {
	fastPolling(t)
	t.Run("UpdatedAndDeployed", func(t *testing.T) {
		root := t.TempDir()
		dir := writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")
		tenant.endpoints["MyMock"] = []string{"https://rt/http/mock"}

		deployed, err := deployE2EOriginal(tenant, root, mockEntry, SuiteMock, time.Second)
		require.NoError(t, err)
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, E2EDeployed{
			ID: "MyMock", Package: "MyPackageE2E", Suite: SuiteMock, Source: E2ESource{ID: "MyMock", Package: "MyPackageE2E"},
			Fingerprint: fingerprint, Endpoints: []string{"https://rt/http/mock"},
		}, deployed)
		require.Equal(t, []string{"upload MyMock", "runtime MyMock", "deploy MyMock", "runtime MyMock", "runtime MyMock", "endpoints MyMock"}, tenant.calls)
		require.Equal(t, "MyMock", tenant.names["MyMock"])
		require.Equal(t, "Bundle-SymbolicName: MyMock; singleton:=true", strings.Split(zipContents(t, tenant.contents["MyMock"])["META-INF/MANIFEST.MF"], "\n")[2])
	})
	t.Run("EndpointsListedAfterTheStart", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")
		tenant.endpoints["MyMock"] = []string{"https://rt/http/mock"}
		tenant.endpointsDelay["MyMock"] = 2

		deployed, err := deployE2EOriginal(tenant, root, mockEntry, SuiteMock, time.Second)
		require.NoError(t, err)
		require.Equal(t, []string{"https://rt/http/mock"}, deployed.Endpoints)
		require.Len(t, tenant.callsMatching("endpoints MyMock"), 3)
	})
	t.Run("NoEndpointAcceptedAfterTheWait", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")

		deployed, err := deployE2EOriginal(tenant, root, mockEntry, SuiteMock, time.Second)
		require.NoError(t, err)
		require.Equal(t, []string{}, deployed.Endpoints)
		require.Greater(t, len(tenant.callsMatching("endpoints MyMock")), 1)
	})
	t.Run("AbsentFromTenantFailsWithoutCreation", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.uploadErr["MyMock"] = fmt.Errorf("%w: 404 - Integration design time artifact not found", ErrUnexpectedStatusCode)

		_, err := deployE2EOriginal(tenant, root, mockEntry, SuiteMock, time.Second)
		require.ErrorContains(t, err, "Integration design time artifact not found")
		require.Equal(t, []string{"upload MyMock"}, tenant.calls)
	})
	t.Run("LiveOriginalUpdatedAndDeployedWithoutParameters", func(t *testing.T) {
		root := t.TempDir()
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")
		tenant.endpoints["MyIflow"] = []string{"https://rt/cxf/orders"}

		deployed, err := deployE2EOriginal(tenant, root, copyAndLiveEntry, SuiteLive, time.Second)
		require.NoError(t, err)
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, E2EDeployed{
			ID: "MyIflow", Package: "MyPackage", Suite: SuiteLive, Source: E2ESource{ID: "MyIflow", Package: "MyPackage"},
			Fingerprint: fingerprint, Endpoints: []string{"https://rt/cxf/orders"},
		}, deployed)
		require.Equal(t, []string{"upload MyIflow", "runtime MyIflow", "deploy MyIflow", "runtime MyIflow", "runtime MyIflow", "endpoints MyIflow"}, tenant.calls)
		require.Contains(t, zipContents(t, tenant.contents["MyIflow"])["META-INF/MANIFEST.MF"], "\nBundle-SymbolicName: MyIflow; singleton:=true\n")
	})
	t.Run("LiveMockRejected", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		entry := mockEntry
		entry.E2ELive = true
		_, err := deployE2EOriginal(tenant, root, entry, SuiteLive, time.Second)
		require.ErrorIs(t, err, ErrInvalidArtifact)
		require.Empty(t, tenant.calls)
	})
	t.Run("MissingFolder", func(t *testing.T) {
		tenant := newFakeTenant()
		_, err := deployE2EOriginal(tenant, t.TempDir(), mockEntry, SuiteMock, time.Second)
		require.Error(t, err)
		require.Empty(t, tenant.calls)
	})
}

func TestDeployE2ECopy(t *testing.T) {
	fastPolling(t)
	t.Run("CreatedWhenAbsent", func(t *testing.T) {
		root := t.TempDir()
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow_E2E")
		tenant.endpoints["MyIflow_E2E"] = []string{"https://rt/http/e2e"}

		deployed, err := deployE2ECopy(tenant, root, copyEntry, copyOf(copyEntry, 0), time.Second)
		require.NoError(t, err)
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, E2EDeployed{
			ID: "MyIflow_E2E", Package: "MyPackageE2E", Suite: SuiteMock, Source: E2ESource{ID: "MyIflow", Package: "MyPackage"},
			Fingerprint: fingerprint, Endpoints: []string{"https://rt/http/e2e"},
		}, deployed)
		require.Equal(t, []string{
			"exists MyIflow_E2E", "create MyIflow_E2E MyPackageE2E",
			"runtime MyIflow_E2E", "deploy MyIflow_E2E", "runtime MyIflow_E2E", "runtime MyIflow_E2E", "endpoints MyIflow_E2E",
		}, tenant.calls)
		require.Equal(t, "MyIflow_E2E", tenant.names["MyIflow_E2E"])
		files := zipContents(t, tenant.contents["MyIflow_E2E"])
		require.Contains(t, files["META-INF/MANIFEST.MF"], "\nBundle-SymbolicName: MyIflow_E2E; singleton:=true\n")
		require.Equal(t, "println 'MyIflow'", files["src/main/resources/script/script1.groovy"])
	})
	t.Run("UpdatedWhenPresentAndOriginalNeverSent", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.existing["MyIflow_E2E"] = true
		tenant.runtime["MyIflow_E2E"] = []runtimeStep{state("STARTED", "t1"), state("STARTED", "t1"), state("STARTED", "t2")}

		_, err := deployE2ECopy(tenant, root, copyEntry, copyOf(copyEntry, 0), time.Second)
		require.NoError(t, err)
		require.Len(t, tenant.callsMatching("upload MyIflow_E2E"), 1)
		require.Empty(t, tenant.callsMatching("create "))
		for _, call := range tenant.calls {
			require.True(t, strings.HasSuffix(call, " MyIflow_E2E") || strings.Contains(call, " MyIflow_E2E "), "call %q must only target the copy", call)
		}
	})
	t.Run("UnknownParameterFailsBeforeDeploy", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.configurations["MyIflow_E2E"] = []Configuration{{Key: "receiver_address", Value: "https://real", DataType: "xsd:string"}}
		entry := copyEntry
		entry.E2E = E2ECopies{{ID: "MyIflow_E2E", Package: "MyPackageE2E", Parameters: map[string]string{
			"receiver_address": "https://mock", "reciever_address": "https://mock",
		}}}

		_, err := deployE2ECopy(tenant, root, entry, copyOf(entry, 0), time.Second)
		require.ErrorIs(t, err, ErrUnknownParameter)
		require.ErrorContains(t, err, "reciever_address")
		require.NotContains(t, err.Error(), "receiver_address")
		require.Empty(t, tenant.callsMatching("set "))
		require.Empty(t, tenant.callsMatching("deploy "))
	})
	t.Run("ParametersSetWithTenantDataType", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow_E2E")
		tenant.configurations["MyIflow_E2E"] = []Configuration{
			{Key: "sender_path", Value: "/orders", DataType: "xsd:string"},
			{Key: "timeout", Value: "30", DataType: "xsd:integer"},
			{Key: "untouched", Value: "keep", DataType: "xsd:string"},
		}
		entry := copyEntry
		entry.E2E = E2ECopies{{ID: "MyIflow_E2E", Package: "MyPackageE2E", Parameters: map[string]string{
			"timeout": "5", "sender_path": "/e2e/orders",
		}}}

		_, err := deployE2ECopy(tenant, root, entry, copyOf(entry, 0), time.Second)
		require.NoError(t, err)
		require.Equal(t, []Configuration{
			{Key: "sender_path", Value: "/e2e/orders", DataType: "xsd:string"},
			{Key: "timeout", Value: "5", DataType: "xsd:integer"},
		}, tenant.set["MyIflow_E2E"])
		require.Less(t, indexOf(tenant.calls, "set MyIflow_E2E timeout"), indexOf(tenant.calls, "deploy MyIflow_E2E"))
	})
	t.Run("MissingLocalFolder", func(t *testing.T) {
		tenant := newFakeTenant()
		_, err := deployE2ECopy(tenant, t.TempDir(), copyEntry, copyOf(copyEntry, 0), time.Second)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.Empty(t, tenant.calls)
	})
	t.Run("CreateFails", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.createErr["MyIflow_E2E"] = errors.New("403 - forbidden")
		_, err := deployE2ECopy(tenant, root, copyEntry, copyOf(copyEntry, 0), time.Second)
		require.ErrorContains(t, err, "create: 403 - forbidden")
		require.Empty(t, tenant.callsMatching("deploy "))
	})
}

func indexOf(calls []string, call string) int {
	for i, c := range calls {
		if c == call {
			return i
		}
	}
	return -1
}

func TestSelectE2E(t *testing.T) {
	plain := Artifact{ID: "Plain", Package: "MyPackage", Version: "active"}
	badPurpose := Artifact{ID: "Bad", Package: "MyPackage", Version: "active", Purpose: "mock"}
	secondCopy := Artifact{ID: "Other", Package: "MyPackage", Version: "active", E2E: E2ECopies{{ID: "Other_E2E", Package: "MyPackageE2E"}}}
	liveOnly := Artifact{ID: "Live", Package: "MyPackage", Version: "active", E2ELive: true}
	mock := func(a Artifact) E2EPlanned { return E2EPlanned{Artifact: a, Kind: E2EKindMock} }
	cp := func(a Artifact, n int) E2EPlanned {
		return E2EPlanned{Artifact: a, Kind: E2EKindCopy, Copy: copyOf(a, n)}
	}
	live := func(a Artifact) E2EPlanned { return E2EPlanned{Artifact: a, Kind: E2EKindLive} }
	all := []Artifact{copyAndLiveEntry, plain, liveOnly, mockEntry, secondCopy, badPurpose}

	require.Equal(t, []E2EPlanned{
		mock(mockEntry), mock(badPurpose),
		cp(copyAndLiveEntry, 0), cp(secondCopy, 0),
		live(copyAndLiveEntry), live(liveOnly),
	}, SelectE2E(all, Suites))
	require.Equal(t, []E2EPlanned{live(copyAndLiveEntry), live(liveOnly)}, SelectE2E(all, []string{SuiteLive}))
	require.Equal(t, []E2EPlanned{
		mock(mockEntry), mock(badPurpose), cp(copyAndLiveEntry, 0), cp(secondCopy, 0),
	}, SelectE2E(all, []string{SuiteMock}))
	require.Empty(t, SelectE2E([]Artifact{plain}, Suites))
	require.Empty(t, SelectE2E([]Artifact{mockEntry, copyEntry}, []string{SuiteLive}))

	planned := SelectE2E([]Artifact{copyAndLiveEntry}, Suites)
	require.Equal(t, "MyIflow_E2E", planned[0].ID())
	require.Equal(t, "MyIflow", planned[1].ID())

	t.Run("LiveCopiesInTheLiveGroup", func(t *testing.T) {
		withLiveCopy := []Artifact{mockAndLiveCopiesEntry, liveOnly, mockEntry}
		planned := SelectE2E(withLiveCopy, Suites)
		require.Equal(t, []E2EPlanned{
			mock(mockEntry), cp(mockAndLiveCopiesEntry, 0), cp(mockAndLiveCopiesEntry, 1), live(liveOnly),
		}, planned)
		var ids, suites []string
		for _, p := range planned {
			ids, suites = append(ids, p.ID()), append(suites, p.Suite())
		}
		require.Equal(t, []string{"MyMock", "MyIflow_E2E", "MyIflow_Live", "Live"}, ids)
		require.Equal(t, []string{SuiteMock, SuiteMock, SuiteLive, SuiteLive}, suites)
	})
	t.Run("LiveSuiteWithLiveCopyOnly", func(t *testing.T) {
		require.Equal(t, []E2EPlanned{cp(mockAndLiveCopiesEntry, 1)}, SelectE2E([]Artifact{mockAndLiveCopiesEntry, mockEntry}, []string{SuiteLive}))
	})
	t.Run("MockSuiteWithLiveCopy", func(t *testing.T) {
		require.Equal(t, []E2EPlanned{mock(mockEntry), cp(mockAndLiveCopiesEntry, 0)}, SelectE2E([]Artifact{mockAndLiveCopiesEntry, mockEntry}, []string{SuiteMock}))
	})
	t.Run("LiveCopyKeepsEntryOrderInTheLiveGroup", func(t *testing.T) {
		require.Equal(t, []E2EPlanned{live(liveOnly), cp(mockAndLiveCopiesEntry, 1)}, SelectE2E([]Artifact{liveOnly, mockAndLiveCopiesEntry}, []string{SuiteLive}))
	})
	t.Run("MalformedEntryStillPlannedForEachSuite", func(t *testing.T) {
		invalid := mockAndLiveCopiesEntry
		invalid.E2ELive = true
		// The entry is invalid (original and live copy); each planned deployment reports the validation failure.
		require.Equal(t, []E2EPlanned{cp(invalid, 0), cp(invalid, 1)}, SelectE2E([]Artifact{invalid}, Suites))
	})
}

// trimMockFingerprint drops the fingerprint of the MyMock entry, built from a folder the test does not keep.
func trimMockFingerprint(entries []string) []string {
	out := append([]string{}, entries...)
	for i, e := range out {
		if strings.HasPrefix(e, "MyMock mock ") {
			out[i] = "MyMock mock "
		}
	}
	return out
}

func contractPath(root string) string {
	return filepath.Join(root, "build", "e2e", "deployment.json")
}

func writeOldContract(t *testing.T, root string) {
	t.Helper()
	writeFiles(t, root, map[string]string{"build/e2e/deployment.json": `{"deployments":[]}`})
}

// writeContractJSON writes build/e2e/deployment.json with the given content.
func writeContractJSON(t *testing.T, root, content string) {
	t.Helper()
	writeFiles(t, root, map[string]string{"build/e2e/deployment.json": content})
}

// contractEntries returns "<id> <suite> <fingerprint>" for each entry of the contract.
func contractEntries(t *testing.T, root string) []string {
	t.Helper()
	data, err := os.ReadFile(contractPath(root))
	require.NoError(t, err)
	var contract E2EContract
	require.NoError(t, json.Unmarshal(data, &contract))
	var out []string
	for _, d := range contract.Deployments {
		out = append(out, d.ID+" "+d.Suite+" "+d.Fingerprint)
	}
	return out
}

const mockSuiteContract = `{"deployments":[
  {"id":"MyMock","package":"MyPackageE2E","suite":"mock","source":{"id":"MyMock","package":"MyPackageE2E"},"fingerprint":"f-mock","endpoints":[]},
  {"id":"MyIflow_E2E","package":"MyPackageE2E","suite":"mock","source":{"id":"MyIflow","package":"MyPackage"},"fingerprint":"f-copy","endpoints":[]}
]}`

func TestDeployE2ESuites(t *testing.T) {
	fastPolling(t)
	t.Run("LiveOriginalsLast", func(t *testing.T) {
		root := t.TempDir()
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")
		tenant.deploysOK("MyIflow_E2E")
		tenant.deploysOK("MyIflow")
		tenant.configurations["MyIflow_E2E"] = []Configuration{{Key: "receiver_address", DataType: "xsd:string"}}

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{copyAndLiveEntry, mockEntry}, Suites, time.Second))
		})
		require.Less(t, indexOf(tenant.calls, "deploy MyMock"), indexOf(tenant.calls, "deploy MyIflow_E2E"))
		require.Less(t, indexOf(tenant.calls, "deploy MyIflow_E2E"), indexOf(tenant.calls, "deploy MyIflow"))
		require.Equal(t, []string{"set MyIflow_E2E receiver_address"}, tenant.callsMatching("set "))
		require.NotContains(t, tenant.calls, "configurations MyIflow")
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		entries := contractEntries(t, root)
		require.Len(t, entries, 3)
		require.Equal(t, "MyIflow live "+fingerprint, entries[2])
	})
	t.Run("LiveSuiteOnly", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{mockEntry, copyAndLiveEntry}, []string{SuiteLive}, time.Second))
		})
		require.Equal(t, []string{"upload MyIflow"}, tenant.callsMatching("upload "))
		require.Equal(t, []string{"deploy MyIflow"}, tenant.callsMatching("deploy "))
		require.Empty(t, tenant.callsMatching("create "))
	})
	t.Run("MockSuiteOnly", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")
		tenant.deploysOK("MyIflow_E2E")
		tenant.configurations["MyIflow_E2E"] = []Configuration{{Key: "receiver_address", DataType: "xsd:string"}}

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{mockEntry, copyAndLiveEntry}, []string{SuiteMock}, time.Second))
		})
		require.Equal(t, []string{"deploy MyMock", "deploy MyIflow_E2E"}, tenant.callsMatching("deploy "))
		require.Empty(t, tenant.callsMatching("upload MyIflow"))
	})
	t.Run("LiveCopyDeployedWithTheLiveSuite", func(t *testing.T) {
		root := t.TempDir()
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")
		tenant.deploysOK("MyIflow_E2E")
		tenant.deploysOK("MyIflow_Live")
		tenant.existing["MyIflow_Live"] = true
		params := []Configuration{
			{Key: "receiver_address", DataType: "xsd:string"}, {Key: "sender_path", DataType: "xsd:string"},
		}
		tenant.configurations["MyIflow_E2E"], tenant.configurations["MyIflow_Live"] = params, params
		tenant.endpoints["MyIflow_Live"] = []string{"https://rt/cxf/live/orders"}

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{mockAndLiveCopiesEntry, mockEntry}, Suites, time.Second))
		})
		require.Equal(t, []string{"deploy MyMock", "deploy MyIflow_E2E", "deploy MyIflow_Live"}, tenant.callsMatching("deploy "))
		require.Equal(t, []string{"create MyIflow_E2E MyPackageE2E"}, tenant.callsMatching("create "))
		require.Equal(t, []string{"upload MyMock", "upload MyIflow_Live"}, tenant.callsMatching("upload "))
		for _, call := range tenant.calls {
			require.False(t, strings.HasSuffix(call, " MyIflow"), "the original must never be touched: %q", call)
		}
		require.ElementsMatch(t, []Configuration{
			{Key: "receiver_address", Value: "https://mock.example/flows", DataType: "xsd:string"},
			{Key: "sender_path", Value: "/e2e/orders", DataType: "xsd:string"},
		}, tenant.set["MyIflow_E2E"])
		require.Equal(t, []Configuration{{Key: "sender_path", Value: "/live/orders", DataType: "xsd:string"}}, tenant.set["MyIflow_Live"])
		files := zipContents(t, tenant.contents["MyIflow_Live"])
		require.Contains(t, files["META-INF/MANIFEST.MF"], "\nBundle-SymbolicName: MyIflow_Live; singleton:=true\n")

		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, []string{"MyMock mock ", "MyIflow_E2E mock " + fingerprint, "MyIflow_Live live " + fingerprint},
			trimMockFingerprint(contractEntries(t, root)))
		data, err := os.ReadFile(contractPath(root))
		require.NoError(t, err)
		var contract E2EContract
		require.NoError(t, json.Unmarshal(data, &contract))
		require.Equal(t, E2EDeployed{
			ID: "MyIflow_Live", Package: "MyPackageE2E", Suite: SuiteLive, Source: E2ESource{ID: "MyIflow", Package: "MyPackage"},
			Fingerprint: fingerprint, Endpoints: []string{"https://rt/cxf/live/orders"},
		}, contract.Deployments[2])
	})
	t.Run("LiveSuiteOnlyDeploysTheLiveCopy", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow_Live")
		tenant.configurations["MyIflow_Live"] = []Configuration{{Key: "sender_path", DataType: "xsd:string"}}

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{mockEntry, mockAndLiveCopiesEntry}, []string{SuiteLive}, time.Second))
		})
		require.Equal(t, []string{"deploy MyIflow_Live"}, tenant.callsMatching("deploy "))
		require.Equal(t, []string{"create MyIflow_Live MyPackageE2E"}, tenant.callsMatching("create "))
		require.Empty(t, tenant.callsMatching("upload "))
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, []string{"MyMock mock f-mock", "MyIflow_E2E mock f-copy", "MyIflow_Live live " + fingerprint}, contractEntries(t, root))
	})
	t.Run("OriginalAndLiveCopySendsNothing", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		writeIflow(t, root, "MyPackage", "MyIflow")
		invalid := mockAndLiveCopiesEntry
		invalid.E2ELive = true
		tenant := newFakeTenant()

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{invalid}, Suites, time.Second)
		})
		require.Error(t, err)
		require.Contains(t, out, "FAILURE deploying MyIflow_E2E")
		require.Contains(t, out, "FAILURE deploying MyIflow_Live")
		require.Contains(t, out, "either the original or a copy")
		require.Equal(t, []string{"token", "csrf"}, tenant.calls)
		_, statErr := os.Stat(contractPath(root))
		require.ErrorIs(t, statErr, os.ErrNotExist)
	})
	t.Run("OtherSuiteKept", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second))
		})
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, []string{"MyMock mock f-mock", "MyIflow_E2E mock f-copy", "MyIflow live " + fingerprint}, contractEntries(t, root))
	})
	t.Run("MockSuiteWrittenBeforeKeptLiveEntries", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, `{"deployments":[{"id":"MyIflow","package":"MyPackage","suite":"live","source":{"id":"MyIflow","package":"MyPackage"},"fingerprint":"f-live","endpoints":[]}]}`)
		mockDir := writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.deploysOK("MyMock")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{mockEntry}, []string{SuiteMock}, time.Second))
		})
		fingerprint, err := fingerprintDir(mockDir)
		require.NoError(t, err)
		require.Equal(t, []string{"MyMock mock " + fingerprint, "MyIflow live f-live"}, contractEntries(t, root))
	})
	t.Run("SelectedSuiteReplaced", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, `{"deployments":[{"id":"MyIflow","package":"MyPackage","suite":"live","source":{"id":"MyIflow","package":"MyPackage"},"fingerprint":"old","endpoints":[]}]}`)
		dir := writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second))
		})
		fingerprint, err := fingerprintDir(dir)
		require.NoError(t, err)
		require.Equal(t, []string{"MyIflow live " + fingerprint}, contractEntries(t, root))
	})
	t.Run("EntryWithoutSuite", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, `{"deployments":[{"id":"MyMock","package":"MyPackageE2E","source":{"id":"MyMock","package":"MyPackageE2E"},"fingerprint":"f-mock","endpoints":[]}]}`)
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second))
		})
		entries := contractEntries(t, root)
		require.Len(t, entries, 2)
		require.Equal(t, "MyMock mock f-mock", entries[0])
	})
	t.Run("InvalidContractTreatedAsEmpty", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, `not json`)
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow")

		captureStdout(t, func() {
			require.NoError(t, DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second))
		})
		require.Len(t, contractEntries(t, root), 1)
	})
	t.Run("FailureRemovesTheContract", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.createErr["MyIflow_E2E"] = errors.New("403 - forbidden")

		captureStdout(t, func() {
			require.Error(t, DeployE2E(tenant, root, []Artifact{copyEntry}, []string{SuiteMock}, time.Second))
		})
		require.NoFileExists(t, contractPath(root))
	})
	t.Run("FailureKeepsTheOtherSuite", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, `{"deployments":[
  {"id":"MyMock","package":"MyPackageE2E","suite":"mock","source":{"id":"MyMock","package":"MyPackageE2E"},"fingerprint":"f-mock","endpoints":[]},
  {"id":"MyIflow","package":"MyPackage","suite":"live","source":{"id":"MyIflow","package":"MyPackage"},"fingerprint":"old","endpoints":[]}
]}`)
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.uploadErr["MyIflow"] = errors.New("404 - not found")

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second)
		})
		require.Error(t, err)
		require.Contains(t, out, "FAILURE deploying MyIflow, upload: 404 - not found")
		require.Equal(t, []string{"MyMock mock f-mock"}, contractEntries(t, root))
	})
	t.Run("CopyFailureNamesTheCopy", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.createErr["MyIflow_E2E"] = errors.New("403 - forbidden")
		tenant.uploadErr["MyIflow"] = errors.New("404 - not found")

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{copyAndLiveEntry}, Suites, time.Second)
		})
		require.Error(t, err)
		require.Contains(t, out, "FAILURE deploying MyIflow_E2E, create: 403 - forbidden")
		require.Contains(t, out, "FAILURE deploying MyIflow, upload: 404 - not found")
	})
	t.Run("AuthenticationFailureKeepsTheOtherSuite", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		tenant := newFakeTenant()
		tenant.tokenErr = errors.New("401")

		err := DeployE2E(tenant, root, []Artifact{liveEntry}, []string{SuiteLive}, time.Second)
		require.ErrorContains(t, err, "RequestToken: 401")
		require.Equal(t, []string{"MyMock mock f-mock", "MyIflow_E2E mock f-copy"}, contractEntries(t, root))
	})
	t.Run("NothingSelectedLeavesTheContractUntouched", func(t *testing.T) {
		root := t.TempDir()
		writeContractJSON(t, root, mockSuiteContract)
		tenant := newFakeTenant()

		require.NoError(t, DeployE2E(tenant, root, []Artifact{mockEntry, copyEntry}, []string{SuiteLive}, time.Second))
		require.Empty(t, tenant.calls)
		data, err := os.ReadFile(contractPath(root))
		require.NoError(t, err)
		require.Equal(t, mockSuiteContract, string(data))
	})
}

func TestDeployE2E(t *testing.T) {
	fastPolling(t)
	t.Run("NothingToDeploy", func(t *testing.T) {
		root := t.TempDir()
		writeOldContract(t, root)
		tenant := newFakeTenant()
		require.NoError(t, DeployE2E(tenant, root, []Artifact{{ID: "Plain", Package: "p", Version: "active"}}, Suites, time.Second))
		require.Empty(t, tenant.calls)
	})
	t.Run("MocksFirstAndContractWritten", func(t *testing.T) {
		root := t.TempDir()
		writeOldContract(t, root)
		copyDir := writeIflow(t, root, "MyPackage", "MyIflow")
		mockDir := writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.existing["MyMock"] = true
		tenant.deploysOK("MyMock")
		tenant.deploysOK("MyIflow_E2E")
		tenant.endpoints["MyIflow_E2E"] = []string{"https://rt/http/e2e/orders"}

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{copyEntry, {ID: "Plain", Package: "MyPackage", Version: "active"}, mockEntry}, Suites, time.Second)
		})
		require.NoError(t, err)
		require.Equal(t, []string{"token", "csrf"}, tenant.calls[:2])
		require.Less(t, indexOf(tenant.calls, "deploy MyMock"), indexOf(tenant.calls, "exists MyIflow_E2E"))
		require.Empty(t, tenant.callsMatching("upload Plain"))
		require.Contains(t, out, "SUCCESS deploying MyMock in MyPackageE2E")
		require.Contains(t, out, "SUCCESS deploying MyIflow_E2E in MyPackageE2E")

		mockFingerprint, err := fingerprintDir(mockDir)
		require.NoError(t, err)
		copyFingerprint, err := fingerprintDir(copyDir)
		require.NoError(t, err)
		data, err := os.ReadFile(contractPath(root))
		require.NoError(t, err)
		require.Equal(t, `{
  "deployments": [
    {
      "id": "MyMock",
      "package": "MyPackageE2E",
      "suite": "mock",
      "source": {
        "id": "MyMock",
        "package": "MyPackageE2E"
      },
      "fingerprint": "`+mockFingerprint+`",
      "endpoints": []
    },
    {
      "id": "MyIflow_E2E",
      "package": "MyPackageE2E",
      "suite": "mock",
      "source": {
        "id": "MyIflow",
        "package": "MyPackage"
      },
      "fingerprint": "`+copyFingerprint+`",
      "endpoints": [
        "https://rt/http/e2e/orders"
      ]
    }
  ]
}
`, string(data))
	})
	t.Run("FailureRemovesContractAndOthersStillProcessed", func(t *testing.T) {
		root := t.TempDir()
		writeOldContract(t, root)
		writeIflow(t, root, "MyPackage", "MyIflow")
		writeIflow(t, root, "MyPackageE2E", "MyMock")
		tenant := newFakeTenant()
		tenant.uploadErr["MyMock"] = errors.New("404 - not found")
		tenant.deploysOK("MyIflow_E2E")

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{mockEntry, copyEntry}, Suites, time.Second)
		})
		require.Error(t, err)
		require.Contains(t, out, "FAILURE deploying MyMock, upload: 404 - not found")
		require.Contains(t, out, "SUCCESS deploying MyIflow_E2E")
		require.Len(t, tenant.callsMatching("deploy MyIflow_E2E"), 1)
		require.NoFileExists(t, contractPath(root))
	})
	t.Run("InvalidEntryReportedAndNothingSent", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		tenant := newFakeTenant()
		tenant.deploysOK("MyIflow_E2E")
		sameID := Artifact{ID: "Other", Package: "MyPackage", Version: "active", E2E: E2ECopies{{ID: "Other", Package: "MyPackageE2E"}}}
		badPurpose := Artifact{ID: "Bad", Package: "MyPackageE2E", Version: "active", Purpose: "mock"}

		var err error
		out := captureStdout(t, func() {
			err = DeployE2E(tenant, root, []Artifact{sameID, badPurpose, copyEntry}, Suites, time.Second)
		})
		require.Error(t, err)
		require.Contains(t, out, "FAILURE deploying Bad, invalid artifact: purpose \"mock\"")
		require.Contains(t, out, "FAILURE deploying Other, invalid artifact: e2e.id \"Other\" is the original's id")
		require.Contains(t, out, "SUCCESS deploying MyIflow_E2E")
		for _, call := range tenant.calls {
			require.NotContains(t, call, "Other")
			require.NotContains(t, call, "Bad")
		}
		require.NoFileExists(t, contractPath(root))
	})
	t.Run("AuthenticationFailure", func(t *testing.T) {
		root := t.TempDir()
		writeOldContract(t, root)
		tenant := newFakeTenant()
		tenant.tokenErr = errors.New("401")
		err := DeployE2E(tenant, root, []Artifact{mockEntry}, Suites, time.Second)
		require.ErrorContains(t, err, "RequestToken: 401")
		require.Equal(t, []string{"token"}, tenant.calls)
		require.NoFileExists(t, contractPath(root))
	})
	t.Run("CSRFFailure", func(t *testing.T) {
		root := t.TempDir()
		writeOldContract(t, root)
		tenant := newFakeTenant()
		tenant.csrfErr = errors.New("403")
		err := DeployE2E(tenant, root, []Artifact{mockEntry}, Suites, time.Second)
		require.ErrorContains(t, err, "FetchCSRFToken: 403")
		require.Equal(t, []string{"token", "csrf"}, tenant.calls)
		require.NoFileExists(t, contractPath(root))
	})
	t.Run("FingerprintStableAcrossRuns", func(t *testing.T) {
		root := t.TempDir()
		writeIflow(t, root, "MyPackage", "MyIflow")
		read := func() []byte {
			tenant := newFakeTenant()
			tenant.deploysOK("MyIflow_E2E")
			captureStdout(t, func() { require.NoError(t, DeployE2E(tenant, root, []Artifact{copyEntry}, Suites, time.Second)) })
			data, err := os.ReadFile(contractPath(root))
			require.NoError(t, err)
			return data
		}
		require.True(t, bytes.Equal(read(), read()))
	})
}

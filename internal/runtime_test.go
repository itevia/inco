package internal

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type runtimeMock struct {
	tokenErr       error
	runtime        RuntimeArtifact
	found          bool
	runtimeErr     error
	errorInfo      string
	errorInfoErr   error
	entryPoints    []EntryPoint
	entryPointsErr error
	draft          DesigntimeInfo
	draftFound     bool
	draftErr       error
	calls          []string
}

func (m *runtimeMock) RequestToken() error {
	m.calls = append(m.calls, "token")
	return m.tokenErr
}

func (m *runtimeMock) RuntimeArtifact(id string) (RuntimeArtifact, bool, error) {
	m.calls = append(m.calls, "runtime "+id)
	return m.runtime, m.found, m.runtimeErr
}

func (m *runtimeMock) RuntimeErrorInformation(id string) (string, error) {
	m.calls = append(m.calls, "error "+id)
	return m.errorInfo, m.errorInfoErr
}

func (m *runtimeMock) ServiceEndpoints(id string) ([]EntryPoint, error) {
	m.calls = append(m.calls, "endpoints "+id)
	return m.entryPoints, m.entryPointsErr
}

func (m *runtimeMock) DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error) {
	m.calls = append(m.calls, "draft "+id+" "+version)
	return m.draft, m.draftFound, m.draftErr
}

func startedIflow() RuntimeArtifact {
	return RuntimeArtifact{ID: "MyIflow", Version: "1.0.1", Name: "My iFlow", Type: "INTEGRATION_FLOW",
		Status: "STARTED", DeployedBy: "someone", DeployedOn: "2026-12-10T19:57:16.756"}
}

func TestInspectRuntimeRequests(t *testing.T) {
	t.Run("StartedIflow", func(t *testing.T) {
		client := &runtimeMock{runtime: startedIflow(), found: true, draftFound: true,
			draft: DesigntimeInfo{ModifiedAt: time.UnixMilli(1797329163890), ModifiedBy: "sb-user"}}
		inspection, err := InspectRuntime(client, "MyIflow")
		require.NoError(t, err)
		require.Equal(t, []string{"token", "runtime MyIflow", "endpoints MyIflow", "draft MyIflow active"}, client.calls)
		require.Equal(t, time.Date(2026, 12, 10, 19, 57, 16, 756_000_000, time.UTC), inspection.DeployedOn)
		require.Equal(t, DraftModified, inspection.Draft.State)
	})

	t.Run("ErrorReadsErrorInformation", func(t *testing.T) {
		runtime := startedIflow()
		runtime.Status = "ERROR"
		client := &runtimeMock{runtime: runtime, found: true, errorInfo: "boom", draftFound: true}
		inspection, err := InspectRuntime(client, "MyIflow")
		require.NoError(t, err)
		require.Equal(t, []string{"token", "runtime MyIflow", "error MyIflow", "endpoints MyIflow", "draft MyIflow active"}, client.calls)
		require.Equal(t, "boom", inspection.Error)
	})

	t.Run("ScriptCollectionHasNoDraft", func(t *testing.T) {
		client := &runtimeMock{runtime: RuntimeArtifact{ID: "MyScripts", Type: "SCRIPT_COLLECTION", Status: "STARTED"}, found: true}
		inspection, err := InspectRuntime(client, "MyScripts")
		require.NoError(t, err)
		require.Equal(t, []string{"token", "runtime MyScripts", "endpoints MyScripts"}, client.calls)
		require.Nil(t, inspection.Draft)
	})

	t.Run("NotDeployed", func(t *testing.T) {
		client := &runtimeMock{}
		inspection, err := InspectRuntime(client, "MyIflow")
		require.NoError(t, err)
		require.False(t, inspection.Deployed)
		require.Equal(t, []string{"token", "runtime MyIflow"}, client.calls)
	})

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &runtimeMock{tokenErr: ErrUnexpectedStatusCode}
		_, err := InspectRuntime(client, "MyIflow")
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Equal(t, []string{"token"}, client.calls)
	})

	t.Run("Errors", func(t *testing.T) {
		boom := errors.New("boom")
		inError := startedIflow()
		inError.Status = "ERROR"
		for name, client := range map[string]*runtimeMock{
			"runtime":     {runtimeErr: boom},
			"error":       {runtime: inError, found: true, errorInfoErr: boom},
			"entryPoints": {runtime: startedIflow(), found: true, entryPointsErr: boom},
			"draft":       {runtime: startedIflow(), found: true, draftErr: boom},
		} {
			_, err := InspectRuntime(client, "MyIflow")
			require.ErrorIs(t, err, boom, name)
		}
	})
}

func TestCompareDraft(t *testing.T) {
	deployed := time.Date(2026, 7, 30, 10, 56, 20, 267_000_000, time.UTC)
	require.Equal(t, DraftUnchanged, compareDraft(DesigntimeInfo{ModifiedAt: time.UnixMilli(1785408977340)}, true, deployed).State, "captured values")
	require.Equal(t, DraftUnchanged, compareDraft(DesigntimeInfo{ModifiedAt: deployed}, true, deployed).State, "same millisecond")
	require.Equal(t, DraftModified, compareDraft(DesigntimeInfo{ModifiedAt: deployed.Add(time.Millisecond)}, true, deployed).State)
	require.Equal(t, DraftNotFound, compareDraft(DesigntimeInfo{}, false, deployed).State)
	require.Equal(t, DraftUnknown, compareDraft(DesigntimeInfo{ModifiedAt: deployed}, true, time.Time{}).State, "unreadable DeployedOn")
	require.Equal(t, DraftUnknown, compareDraft(DesigntimeInfo{}, true, deployed).State, "no ModifiedAt")

	client := &runtimeMock{runtime: startedIflow(), found: true, draftFound: true, draft: DesigntimeInfo{ModifiedAt: deployed}}
	client.runtime.DeployedOn = "10/12/2026"
	inspection, err := InspectRuntime(client, "MyIflow")
	require.NoError(t, err)
	require.Equal(t, DraftUnknown, inspection.Draft.State)
}

func TestRenderRuntime(t *testing.T) {
	modified := RuntimeInspection{
		ID: "MyIflow", Deployed: true, Runtime: startedIflow(),
		DeployedOn:  time.Date(2026, 12, 10, 19, 57, 16, 756_000_000, time.UTC),
		EntryPoints: []EntryPoint{{Protocol: "SOAP", URL: "https://tenant/cxf/send"}},
		Draft:       &DraftComparison{State: DraftModified, ModifiedAt: time.UnixMilli(1797329163890), ModifiedBy: "sb-user"},
	}

	t.Run("Text", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(modified, &out, false))
		require.Equal(t, ""+
			"ID        MyIflow\n"+
			"Name      My iFlow\n"+
			"Type      INTEGRATION_FLOW\n"+
			"Status    STARTED\n"+
			"Version   1.0.1\n"+
			"Deployed  2026-12-10T19:57:16Z by someone\n"+
			"Draft     modified since deployment, 2026-12-15T10:06:03Z by sb-user\n"+
			"\n"+
			"PROTOCOL   URL\n"+
			"SOAP       https://tenant/cxf/send\n", out.String())
	})

	t.Run("TextErrorScriptCollection", func(t *testing.T) {
		inError := RuntimeInspection{ID: "MyScripts", Deployed: true,
			Runtime: RuntimeArtifact{ID: "MyScripts", Type: "SCRIPT_COLLECTION", Status: "ERROR", DeployedOn: "10/12/2026"},
			Error:   "Authentication failed (truncated by the tenant)"}
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(inError, &out, false))
		require.Contains(t, out.String(), "Deployed  10/12/2026\n")
		require.Contains(t, out.String(), "Error     Authentication failed (truncated by the tenant)\n")
		require.NotContains(t, out.String(), "Draft")
		require.Contains(t, out.String(), "\nPROTOCOL   URL\n")
	})

	t.Run("TextDraftStates", func(t *testing.T) {
		for state, want := range map[string]string{
			DraftUnchanged: "Draft     unchanged since deployment\n",
			DraftNotFound:  "Draft     not found on the tenant\n",
			DraftUnknown:   "Draft     unknown, the dates cannot be compared\n",
		} {
			inspection := modified
			inspection.Draft = &DraftComparison{State: state}
			var out bytes.Buffer
			require.NoError(t, RenderRuntime(inspection, &out, false))
			require.Contains(t, out.String(), want)
		}
	})

	t.Run("TextNotDeployed", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(RuntimeInspection{ID: "MyIflow"}, &out, false))
		require.Equal(t, "ID      MyIflow\nStatus  NOT DEPLOYED\n", out.String())
	})

	t.Run("JSON", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(modified, &out, true))
		var got map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &got))
		require.Equal(t, "2026-12-10T19:57:16Z", got["deployedOn"])
		require.Equal(t, map[string]any{"state": "modified", "modified": "2026-12-15T10:06:03Z", "modifiedBy": "sb-user"}, got["draft"])
		require.Equal(t, []any{map[string]any{"protocol": "SOAP", "url": "https://tenant/cxf/send"}}, got["entryPoints"])
		require.NotContains(t, got, "error")
	})

	t.Run("JSONScriptCollection", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(RuntimeInspection{ID: "MyScripts", Deployed: true,
			Runtime: RuntimeArtifact{ID: "MyScripts", Type: "SCRIPT_COLLECTION", Status: "STARTED"}}, &out, true))
		require.Contains(t, out.String(), "\n  \"entryPoints\": []\n}\n")
		require.NotContains(t, out.String(), `"error"`)
		require.NotContains(t, out.String(), `"draft"`)
	})

	t.Run("JSONNotDeployed", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderRuntime(RuntimeInspection{ID: "MyIflow"}, &out, true))
		require.Equal(t, "{\n  \"id\": \"MyIflow\",\n  \"status\": \"NOT_DEPLOYED\"\n}\n", out.String())
	})
}

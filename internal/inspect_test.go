package internal

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type inspectorMock struct {
	tokenErr      error
	info          DesigntimeInfo
	found         bool
	infoErr       error
	parameters    []Configuration
	parametersErr error
	resources     []Resource
	resourcesErr  error
	calls         []string
}

func (m *inspectorMock) RequestToken() error {
	m.calls = append(m.calls, "token")
	return m.tokenErr
}

func (m *inspectorMock) DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error) {
	m.calls = append(m.calls, "entity "+id+" "+version)
	return m.info, m.found, m.infoErr
}

func (m *inspectorMock) ListConfigurations(id, version string) ([]Configuration, error) {
	m.calls = append(m.calls, "parameters "+id+" "+version)
	return m.parameters, m.parametersErr
}

func (m *inspectorMock) ListResources(id, version string) ([]Resource, error) {
	m.calls = append(m.calls, "resources "+id+" "+version)
	return m.resources, m.resourcesErr
}

func TestResolveInspectVersion(t *testing.T) {
	artifacts := []Artifact{
		{ID: "Pinned", Package: "P", Version: "1.0.3"},
		{ID: "Twice", Package: "P", Version: "1.0.1"},
		{ID: "Twice", Package: "Q", Version: "1.0.2"},
	}
	tests := []struct {
		name, id, version, want string
	}{
		{name: "Flag", id: "Pinned", version: "active", want: "active"},
		{name: "SingleEntry", id: "Pinned", want: "1.0.3"},
		{name: "DeclaredTwice", id: "Twice", want: "active"},
		{name: "NoEntry", id: "Other", want: "active"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveInspectVersion(artifacts, tt.id, tt.version)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
	for _, id := range []string{"", "a/b", `a\b`, "a..b"} {
		_, err := ResolveInspectVersion(artifacts, id, "")
		require.ErrorIs(t, err, ErrInvalidArtifact, id)
	}
}

func TestInspectArtifact(t *testing.T) {
	info := DesigntimeInfo{ID: "MyIflow", Version: "1.0.1"}

	t.Run("WithoutResources", func(t *testing.T) {
		client := &inspectorMock{info: info, found: true, parameters: []Configuration{{Key: "z"}, {Key: "a"}, {Key: "m"}}}
		inspection, err := InspectArtifact(client, "MyIflow", "active", false)
		require.NoError(t, err)
		require.Equal(t, []string{"token", "entity MyIflow active", "parameters MyIflow active"}, client.calls)
		require.Equal(t, []Configuration{{Key: "a"}, {Key: "m"}, {Key: "z"}}, inspection.Parameters)
		require.False(t, inspection.WithResources)
		require.Equal(t, "active", inspection.RequestedVersion)
	})

	t.Run("WithResources", func(t *testing.T) {
		client := &inspectorMock{info: info, found: true, resources: []Resource{
			{Name: "b.xsl", Type: "xslt"}, {Name: "z.groovy", Type: "groovy"}, {Name: "a.xsl", Type: "xslt"},
		}}
		inspection, err := InspectArtifact(client, "MyIflow", "1.0.3", true)
		require.NoError(t, err)
		require.Equal(t, []string{"token", "entity MyIflow 1.0.3", "parameters MyIflow 1.0.3", "resources MyIflow 1.0.3"}, client.calls)
		require.Equal(t, []Resource{{Name: "z.groovy", Type: "groovy"}, {Name: "a.xsl", Type: "xslt"}, {Name: "b.xsl", Type: "xslt"}}, inspection.Resources)
	})

	t.Run("NotFound", func(t *testing.T) {
		client := &inspectorMock{}
		_, err := InspectArtifact(client, "Unknown", "1.0.3", true)
		require.ErrorIs(t, err, ErrArtifactNotFound)
		require.ErrorContains(t, err, "Unknown (1.0.3)")
		require.Equal(t, []string{"token", "entity Unknown 1.0.3"}, client.calls)
	})

	t.Run("Errors", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := InspectArtifact(&inspectorMock{infoErr: boom}, "X", "active", false)
		require.ErrorIs(t, err, boom)
		_, err = InspectArtifact(&inspectorMock{found: true, parametersErr: boom}, "X", "active", false)
		require.ErrorIs(t, err, boom)
		_, err = InspectArtifact(&inspectorMock{found: true, resourcesErr: boom}, "X", "active", true)
		require.ErrorIs(t, err, boom)
	})

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &inspectorMock{tokenErr: ErrUnexpectedStatusCode}
		_, err := InspectArtifact(client, "X", "active", true)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Equal(t, []string{"token"}, client.calls)
	})
}

func TestRenderInspection(t *testing.T) {
	inspection := Inspection{
		RequestedVersion: "active",
		Info: DesigntimeInfo{
			ID: "MyIflow", Version: "1.0.1", PackageID: "MyPackage", Name: "My iFlow",
			CreatedBy: "someone", CreatedAt: time.UnixMilli(1796836021430),
			ModifiedBy: "sb-user", ModifiedAt: time.UnixMilli(1797329163890),
		},
		Parameters: []Configuration{
			{Key: "client_id", DataType: "xsd:string"},
			{Key: "endpoint", DataType: "xsd:string", Value: "/send"},
		},
	}

	t.Run("Text", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderInspection(inspection, &out, false))
		require.Equal(t, ""+
			"ID           MyIflow\n"+
			"Version      1.0.1 (active)\n"+
			"Package      MyPackage\n"+
			"Name         My iFlow\n"+
			"Description  \n"+
			"Sender       \n"+
			"Receiver     \n"+
			"Created      2026-12-09T17:07:01Z by someone\n"+
			"Modified     2026-12-15T10:06:03Z by sb-user\n"+
			"\n"+
			"PARAMETER   TYPE         VALUE\n"+
			"client_id   xsd:string   \n"+
			"endpoint    xsd:string   /send\n", out.String())
	})

	t.Run("TextPinnedWithResources", func(t *testing.T) {
		pinned := inspection
		pinned.RequestedVersion = "1.0.1"
		pinned.WithResources = true
		pinned.Resources = []Resource{{Name: "Proxy.wsdl", Type: "wsdl", ReferencedType: "wsdl", Size: "37614", SizeUnit: "Bytes"}}
		var out bytes.Buffer
		require.NoError(t, RenderInspection(pinned, &out, false))
		require.Contains(t, out.String(), "Version      1.0.1\n")
		require.Contains(t, out.String(), "\nRESOURCE     TYPE   REFERENCED   SIZE\nProxy.wsdl   wsdl   wsdl         37614 Bytes\n")
	})

	t.Run("JSONWithoutResources", func(t *testing.T) {
		var out bytes.Buffer
		require.NoError(t, RenderInspection(inspection, &out, true))
		require.True(t, bytes.HasPrefix(out.Bytes(), []byte("{\n  \"id\": \"MyIflow\",\n  \"version\": \"1.0.1\",\n")), out.String())
		var got map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &got))
		require.NotContains(t, got, "resources")
		require.Equal(t, "1.0.1", got["version"])
		require.Equal(t, "active", got["requestedVersion"])
		require.Equal(t, "2026-12-15T10:06:03Z", got["modified"])
		require.Equal(t, "", got["description"])
		require.Len(t, got["parameters"], 2)
		require.Equal(t, map[string]any{"key": "endpoint", "dataType": "xsd:string", "value": "/send"}, got["parameters"].([]any)[1])
	})

	t.Run("JSONWithNoResources", func(t *testing.T) {
		withResources := inspection
		withResources.WithResources = true
		withResources.Parameters = nil
		var out bytes.Buffer
		require.NoError(t, RenderInspection(withResources, &out, true))
		require.Contains(t, out.String(), "\n  \"parameters\": [],\n")
		require.Contains(t, out.String(), "\n  \"resources\": []\n}\n")
	})
}

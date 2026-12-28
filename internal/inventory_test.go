package internal

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeInventoryClient serves packages and artifacts from memory and records calls.
type fakeInventoryClient struct {
	tokenErr    error
	packages    []Package
	packagesErr error
	// artifacts by package ID; a package missing from the map is unknown.
	artifacts map[string][]PackageArtifact
	// errors by "package/type".
	artifactErrs map[string]error
	calls        []string
}

func (c *fakeInventoryClient) RequestToken() error {
	c.calls = append(c.calls, "token")
	return c.tokenErr
}

func (c *fakeInventoryClient) ListPackages() ([]Package, error) {
	c.calls = append(c.calls, "packages")
	return c.packages, c.packagesErr
}

func (c *fakeInventoryClient) ListPackageArtifacts(packageID string, kind ArtifactType) ([]PackageArtifact, error) {
	c.calls = append(c.calls, packageID+"/"+string(kind))
	if err := c.artifactErrs[packageID+"/"+string(kind)]; err != nil {
		return nil, err
	}
	all, ok := c.artifacts[packageID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	var out []PackageArtifact
	for _, a := range all {
		if a.Type == kind {
			out = append(out, a)
		}
	}
	return out, nil
}

func art(pkg string, kind ArtifactType, id string) PackageArtifact {
	return PackageArtifact{PackageID: pkg, Type: kind, ID: id, Name: id + " name", Version: "1.0.0"}
}

func TestParsePackageIDs(t *testing.T) {
	require.Empty(t, ParsePackageIDs(nil))
	require.Empty(t, ParsePackageIDs([]string{"", " , "}))
	require.Equal(t, []string{"A", "B"}, ParsePackageIDs([]string{"A", "B"}))
	require.Equal(t, []string{"A", "B"}, ParsePackageIDs([]string{"A,B"}))
	require.Equal(t, []string{"B", "A", "C"}, ParsePackageIDs([]string{" B , A", "A", "", "C,B"}))
}

func TestParseArtifactTypes(t *testing.T) {
	all := []ArtifactType{ArtifactTypeIflow, ArtifactTypeValueMapping, ArtifactTypeMessageMapping, ArtifactTypeScriptCollection}

	kinds, err := ParseArtifactTypes(nil)
	require.NoError(t, err)
	require.Equal(t, all, kinds)
	kinds, err = ParseArtifactTypes([]string{" ", ","})
	require.NoError(t, err)
	require.Equal(t, all, kinds)

	kinds, err = ParseArtifactTypes([]string{"value-mapping,iflow", "iflow"})
	require.NoError(t, err)
	require.Equal(t, []ArtifactType{ArtifactTypeValueMapping, ArtifactTypeIflow}, kinds)

	_, err = ParseArtifactTypes([]string{"iflow", "mapping"})
	require.ErrorIs(t, err, ErrUnknownArtifactType)
	for _, text := range []string{`"mapping"`, "iflow", "value-mapping", "message-mapping", "script-collection"} {
		require.ErrorContains(t, err, text)
	}
}

func TestListInventoryPackages(t *testing.T) {
	client := &fakeInventoryClient{packages: []Package{{ID: "ItePayments"}, {ID: "IteOrders"}}}
	packages, err := ListInventoryPackages(client)
	require.NoError(t, err)
	require.Equal(t, []Package{{ID: "IteOrders"}, {ID: "ItePayments"}}, packages)
	require.Equal(t, []string{"token", "packages"}, client.calls)

	client = &fakeInventoryClient{tokenErr: errors.New("rejected")}
	_, err = ListInventoryPackages(client)
	require.ErrorContains(t, err, "rejected")
	require.Equal(t, []string{"token"}, client.calls)

	client = &fakeInventoryClient{packagesErr: ErrUnexpectedStatusCode}
	_, err = ListInventoryPackages(client)
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)

	packages, err = ListInventoryPackages(&fakeInventoryClient{})
	require.NoError(t, err)
	require.NotNil(t, packages)
	require.Empty(t, packages)
}

func TestListInventoryArtifacts(t *testing.T) {
	tenant := func() *fakeInventoryClient {
		return &fakeInventoryClient{
			packages: []Package{{ID: "B"}, {ID: "A"}},
			artifacts: map[string][]PackageArtifact{
				"A": {art("A", ArtifactTypeValueMapping, "VM_1"), art("A", ArtifactTypeIflow, "Z_Flow"), art("A", ArtifactTypeIflow, "B_Flow")},
				"B": {art("B", ArtifactTypeScriptCollection, "SC_1"), art("B", ArtifactTypeMessageMapping, "MM_1")},
				"E": {},
			},
		}
	}
	all := ArtifactTypes()

	t.Run("all packages, all types, sorted", func(t *testing.T) {
		client := tenant()
		artifacts, err := ListInventoryArtifacts(client, nil, all)
		require.NoError(t, err)
		require.Equal(t, []PackageArtifact{
			art("A", ArtifactTypeIflow, "B_Flow"),
			art("A", ArtifactTypeIflow, "Z_Flow"),
			art("A", ArtifactTypeValueMapping, "VM_1"),
			art("B", ArtifactTypeMessageMapping, "MM_1"),
			art("B", ArtifactTypeScriptCollection, "SC_1"),
		}, artifacts)
		require.Equal(t, []string{"token", "packages",
			"B/iflow", "B/value-mapping", "B/message-mapping", "B/script-collection",
			"A/iflow", "A/value-mapping", "A/message-mapping", "A/script-collection"}, client.calls)
	})

	t.Run("selected packages do not list the tenant", func(t *testing.T) {
		client := tenant()
		artifacts, err := ListInventoryArtifacts(client, []string{"B"}, all)
		require.NoError(t, err)
		require.Len(t, artifacts, 2)
		require.NotContains(t, client.calls, "packages")
	})

	t.Run("type restricts the calls", func(t *testing.T) {
		client := tenant()
		artifacts, err := ListInventoryArtifacts(client, []string{"A"}, []ArtifactType{ArtifactTypeIflow})
		require.NoError(t, err)
		require.Equal(t, []PackageArtifact{art("A", ArtifactTypeIflow, "B_Flow"), art("A", ArtifactTypeIflow, "Z_Flow")}, artifacts)
		require.Equal(t, []string{"token", "A/iflow"}, client.calls)
	})

	t.Run("no type means all types", func(t *testing.T) {
		client := tenant()
		_, err := ListInventoryArtifacts(client, []string{"A"}, nil)
		require.NoError(t, err)
		require.Len(t, client.calls, 5)
	})

	t.Run("empty package", func(t *testing.T) {
		artifacts, err := ListInventoryArtifacts(tenant(), []string{"E"}, all)
		require.NoError(t, err)
		require.NotNil(t, artifacts)
		require.Empty(t, artifacts)
	})

	t.Run("unknown package", func(t *testing.T) {
		_, err := ListInventoryArtifacts(tenant(), []string{"A", "Missing"}, all)
		require.ErrorIs(t, err, ErrPackageNotFound)
		require.ErrorContains(t, err, "Missing")
	})

	t.Run("forbidden type names package and type", func(t *testing.T) {
		client := tenant()
		client.artifactErrs = map[string]error{"B/value-mapping": fmt.Errorf("%w: 403 - forbidden", ErrUnexpectedStatusCode)}
		artifacts, err := ListInventoryArtifacts(client, []string{"A", "B"}, all)
		require.Nil(t, artifacts)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.ErrorContains(t, err, "package B")
		require.ErrorContains(t, err, "type value-mapping")
	})

	t.Run("token failure", func(t *testing.T) {
		client := tenant()
		client.tokenErr = errors.New("rejected")
		_, err := ListInventoryArtifacts(client, nil, all)
		require.ErrorContains(t, err, "rejected")
		require.Equal(t, []string{"token"}, client.calls)
	})

	t.Run("package listing failure", func(t *testing.T) {
		client := tenant()
		client.packagesErr = ErrUnexpectedStatusCode
		_, err := ListInventoryArtifacts(client, nil, all)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	})
}

func TestRenderPackages(t *testing.T) {
	packages := []Package{
		{ID: "IteOrders", Name: "Itevia Orders & Co", Version: "1.0.3"},
		{ID: "ItePayments", Name: "Itevia Payments", Version: "1.2.0", Modified: time.Date(2026, time.November, 30, 23, 30, 0, 0, time.FixedZone("x", -2*3600))},
	}

	var table bytes.Buffer
	require.NoError(t, RenderPackages(packages, &table, false))
	require.Equal(t, ""+
		"ID            NAME                 VERSION   MODIFIED\n"+
		"IteOrders     Itevia Orders & Co   1.0.3     \n"+
		"ItePayments   Itevia Payments      1.2.0     2026-12-01\n", table.String())

	var out bytes.Buffer
	require.NoError(t, RenderPackages(packages, &out, true))
	require.Equal(t, `[
  {
    "id": "IteOrders",
    "name": "Itevia Orders & Co",
    "version": "1.0.3",
    "modified": ""
  },
  {
    "id": "ItePayments",
    "name": "Itevia Payments",
    "version": "1.2.0",
    "modified": "2026-12-01T01:30:00Z"
  }
]
`, out.String())

	table.Reset()
	require.NoError(t, RenderPackages(nil, &table, false))
	require.Equal(t, "ID   NAME   VERSION   MODIFIED\n", table.String())
	out.Reset()
	require.NoError(t, RenderPackages(nil, &out, true))
	require.Equal(t, "[]\n", out.String())
}

func TestRenderArtifacts(t *testing.T) {
	artifacts := []PackageArtifact{
		{PackageID: "ItePayments", Type: ArtifactTypeIflow, ID: "Payment_Inbound", Name: "Payment Inbound", Version: "1.0.7"},
		{PackageID: "ItePayments", Type: ArtifactTypeValueMapping, ID: "VM_Currency", Name: "Currency\twith tab", Version: "1.0.0"},
	}

	var table bytes.Buffer
	require.NoError(t, RenderArtifacts(artifacts, &table, false))
	require.Equal(t, ""+
		"PACKAGE       TYPE            ID                NAME                VERSION\n"+
		"ItePayments   iflow           Payment_Inbound   Payment Inbound     1.0.7\n"+
		"ItePayments   value-mapping   VM_Currency       Currency with tab   1.0.0\n", table.String())

	var out bytes.Buffer
	require.NoError(t, RenderArtifacts(artifacts[:1], &out, true))
	require.Equal(t, `[
  {
    "packageId": "ItePayments",
    "type": "iflow",
    "id": "Payment_Inbound",
    "name": "Payment Inbound",
    "version": "1.0.7"
  }
]
`, out.String())

	table.Reset()
	require.NoError(t, RenderArtifacts(nil, &table, false))
	require.Equal(t, "PACKAGE   TYPE   ID   NAME   VERSION\n", table.String())
	out.Reset()
	require.NoError(t, RenderArtifacts(nil, &out, true))
	require.Equal(t, "[]\n", out.String())
}

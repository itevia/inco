package internal

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type initInventoryMock struct {
	tokenErr  error
	artifacts map[string][]PackageArtifact
	errs      map[string]error
	calls     []string
}

func (m *initInventoryMock) RequestToken() error {
	m.calls = append(m.calls, "token")
	return m.tokenErr
}

func (m *initInventoryMock) ListPackages() ([]Package, error) {
	m.calls = append(m.calls, "packages")
	return nil, nil
}

func (m *initInventoryMock) ListPackageArtifacts(packageID string, kind ArtifactType) ([]PackageArtifact, error) {
	m.calls = append(m.calls, "list "+packageID+" "+string(kind))
	return m.artifacts[packageID], m.errs[packageID]
}

func TestRenderManifest(t *testing.T) {
	out, err := RenderManifest(nil)
	require.NoError(t, err)
	require.Equal(t, "artifacts: []\n", string(out))

	iflows := []PackageArtifact{
		{PackageID: "IteOrders", Type: ArtifactTypeIflow, ID: "Order_Inbound"},
		{PackageID: "ItePayments", Type: ArtifactTypeIflow, ID: "Payment_Inbound"},
	}
	out, err = RenderManifest(iflows)
	require.NoError(t, err)
	require.Equal(t, ""+
		"artifacts:\n"+
		"  - id: Order_Inbound\n"+
		"    package: IteOrders\n"+
		"    version: active\n"+
		"  - id: Payment_Inbound\n"+
		"    package: ItePayments\n"+
		"    version: active\n", string(out))
	require.Equal(t, []Artifact{
		{ID: "Order_Inbound", Package: "IteOrders", Version: "active"},
		{ID: "Payment_Inbound", Package: "ItePayments", Version: "active"},
	}, mustLoadConfig(t, out).Artifacts)
}

func TestRenderManifestQuotesValues(t *testing.T) {
	iflows := []PackageArtifact{
		{PackageID: "1.0", ID: "123"},
		{PackageID: "a: b", ID: "yes"},
		{PackageID: "P", ID: "#hash"},
	}
	out, err := RenderManifest(iflows)
	require.NoError(t, err)
	require.Equal(t, []Artifact{
		{ID: "123", Package: "1.0", Version: "active"},
		{ID: "yes", Package: "a: b", Version: "active"},
		{ID: "#hash", Package: "P", Version: "active"},
	}, mustLoadConfig(t, out).Artifacts, string(out))
}

func TestListPackageIflows(t *testing.T) {
	client := &initInventoryMock{artifacts: map[string][]PackageArtifact{
		"ItePayments": {
			{PackageID: "ItePayments", Type: ArtifactTypeIflow, ID: "Payment_Outbound"},
			{PackageID: "ItePayments", Type: ArtifactTypeIflow, ID: "Payment_Inbound"},
		},
		"IteOrders": {{PackageID: "IteOrders", Type: ArtifactTypeIflow, ID: "Order_Inbound"}},
	}}
	iflows, err := ListPackageIflows(client, []string{"ItePayments", "IteOrders", "Empty"})
	require.NoError(t, err)
	require.Equal(t, []string{"token", "list ItePayments iflow", "list IteOrders iflow", "list Empty iflow"}, client.calls)
	ids := []string{}
	for _, i := range iflows {
		ids = append(ids, i.PackageID+"/"+i.ID)
	}
	require.Equal(t, []string{"IteOrders/Order_Inbound", "ItePayments/Payment_Inbound", "ItePayments/Payment_Outbound"}, ids)

	client = &initInventoryMock{tokenErr: ErrUnexpectedStatusCode}
	_, err = ListPackageIflows(client, []string{"ItePayments"})
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.Equal(t, []string{"token"}, client.calls)

	boom := errors.New("not found")
	client = &initInventoryMock{errs: map[string]error{"Unknown": boom}}
	_, err = ListPackageIflows(client, []string{"ItePayments", "Unknown"})
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "Unknown")
}

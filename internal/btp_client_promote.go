package internal

import (
	"encoding/json"
	"fmt"
	"net/http"
)

const (
	packageURL       = "%s/api/v1/IntegrationPackages('%s')"
	saveAsVersionURL = "%s/api/v1/IntegrationDesigntimeArtifactSaveAsVersion?Id='%s'&SaveAsVersion='%s'"
)

// PackageInfo is the part of an integration package that a promotion copies
// when it creates the package on the target.
type PackageInfo struct {
	ID          string `json:"Id"`
	Name        string `json:"Name"`
	ShortText   string `json:"ShortText"`
	Description string `json:"Description"`
}

// GetPackage returns the package id, and false when the tenant does not find it.
func (c *BTPClient) GetPackage(id string) (PackageInfo, bool, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(packageURL, c.apiURL, odataKey(id)), nil)
	if err != nil {
		return PackageInfo{}, false, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return PackageInfo{}, false, nil
	default:
		return PackageInfo{}, false, unexpectedStatus(status, body)
	}
	var response struct {
		D PackageInfo `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return PackageInfo{}, false, fmt.Errorf("reading package %s: %w", id, err)
	}
	return response.D, true, nil
}

// CreatePackage creates an integration package. The tenant requires a ShortText.
func (c *BTPClient) CreatePackage(info PackageInfo) error {
	if info.ShortText == "" {
		info.ShortText = info.Name
	}
	payload, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return c.expect(true, http.MethodPost, fmt.Sprintf(packagesURL, c.apiURL), payload, http.StatusCreated, http.StatusOK)
}

// SaveAsVersion saves the draft of id as version. The tenant accepts the
// current version number.
func (c *BTPClient) SaveAsVersion(id, version string) error {
	return c.expect(true, http.MethodPost, fmt.Sprintf(saveAsVersionURL, c.apiURL, odataKey(id), odataKey(version)), nil,
		http.StatusOK, http.StatusCreated, http.StatusNoContent)
}

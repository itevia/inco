package internal

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetPackage(t *testing.T) {
	client, hc := newE2EClient(
		response(http.StatusOK, `{"d":{"Id":"P'1","Name":"Pay","ShortText":"short","Description":"long"}}`),
		response(http.StatusNotFound, `{}`),
		response(http.StatusInternalServerError, `boom`),
	)
	info, found, err := client.GetPackage("P'1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, PackageInfo{ID: "P'1", Name: "Pay", ShortText: "short", Description: "long"}, info)
	require.Equal(t, "/api/v1/IntegrationPackages('P%27%271')", hc.requests[0].URL.RequestURI())
	require.Empty(t, hc.requests[0].Header.Get(xcsrfToken))

	_, found, err = client.GetPackage("Missing")
	require.NoError(t, err)
	require.False(t, found)

	_, _, err = client.GetPackage("Broken")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.ErrorContains(t, err, "boom")
}

func TestCreatePackage(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusCreated, `{}`), response(http.StatusBadRequest, `special character`))
	require.NoError(t, client.CreatePackage(PackageInfo{ID: "Pay", Name: "Payments"}))
	require.Equal(t, http.MethodPost, hc.requests[0].Method)
	require.Equal(t, "/api/v1/IntegrationPackages", hc.requests[0].URL.RequestURI())
	require.Equal(t, "mycsrftoken", hc.requests[0].Header.Get(xcsrfToken))
	require.JSONEq(t, `{"Id":"Pay","Name":"Payments","ShortText":"Payments","Description":""}`, hc.bodies[0])

	err := client.CreatePackage(PackageInfo{ID: "Pay-1", Name: "x", ShortText: "y"})
	require.ErrorContains(t, err, "special character")
}

func TestSaveAsVersion(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusOK, ``), response(http.StatusBadRequest, `bad version`))
	require.NoError(t, client.SaveAsVersion("My Flow", "1.0.7"))
	require.Equal(t, http.MethodPost, hc.requests[0].Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifactSaveAsVersion?Id='My%20Flow'&SaveAsVersion='1.0.7'", hc.requests[0].URL.RequestURI())
	require.Equal(t, "mycsrftoken", hc.requests[0].Header.Get(xcsrfToken))
	require.ErrorContains(t, client.SaveAsVersion("X", "x"), "bad version")
}

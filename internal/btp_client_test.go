package internal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	ttokenURL     = "https://itevia.com/oauth/token"
	tapiURL       = "https://api.itevia.com"
	tclientID     = "clientid"
	tclientSecret = "clientsecret"
	tapiBadURL    = "://bad-url"
)

func TestBuildOauth2AuthRequest(t *testing.T) {
	_, err := buildOauth2AuthRequest("://bad-url", "clientid", "clientsecret")
	require.Error(t, err)
	request, err := buildOauth2AuthRequest("https://itevia.com/oauth/token", "clientid", "clientsecret")
	require.Nil(t, err)
	require.Equal(t, "/oauth/token?grant_type=client_credentials", request.URL.RequestURI())
	require.Equal(t, fmt.Sprintf("Basic %s", base64.StdEncoding.EncodeToString([]byte("clientid:clientsecret"))), request.Header.Get("Authorization"))
	require.Equal(t, "application/x-www-form-urlencoded", request.Header.Get("Content-Type"))
}

func TestBuildFetchCSRFRequest(t *testing.T) {
	_, err := buildFetchCSRFRequest("://bad-url", "myaccesstoken")
	require.Error(t, err)
	request, err := buildFetchCSRFRequest("https://itevia.com", "myaccesstoken")
	require.Nil(t, err)
	require.Equal(t, "/api/v1/", request.URL.RequestURI())
	require.Equal(t, "Bearer myaccesstoken", request.Header.Get("Authorization"))
	require.Equal(t, xcsrfFetch, request.Header.Get(xcsrfToken))
}

func TestBuildUpdateResourceRequest(t *testing.T) {
	_, err := buildUpdateResourceRequest("://bad-url", Iflow{ID: "iflowid", Version: "iflowversion"}, Script{ID: "scriptid", Type: "scripttype", Path: "scriptpath"}, []byte("{\"a\":\"b\"}"), "myaccesstoken", "myxscrftoken")
	require.Error(t, err)
	request, err := buildUpdateResourceRequest("https://api.itevia.com", Iflow{ID: "iflowid", Version: "iflowversion"}, Script{ID: "scriptid", Type: "scripttype", Path: "scriptpath"}, []byte("{\"a\":\"b\"}"), "myaccesstoken", "myxscrftoken")
	require.Nil(t, err)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='iflowid',Version='iflowversion')/$links/Resources(Name='scriptid',ResourceType='scripttype')", request.URL.RequestURI())
	require.Equal(t, "Bearer myaccesstoken", request.Header.Get("Authorization"))
	require.Equal(t, "myxscrftoken", request.Header.Get(xcsrfToken))
	require.Equal(t, "application/json", request.Header.Get("Content-Type"))
}

func TestGetAccessTokenFromResponse(t *testing.T) {
	_, err := getAccessTokenFromResponse(&http.Response{
		StatusCode: http.StatusBadRequest,
	})
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)

	_, err = getAccessTokenFromResponse(&http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader([]byte(`{"a":"b"}`))),
	})
	require.ErrorIs(t, err, ErrEmptyAccessToken)

	_, err = getAccessTokenFromResponse(&http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader([]byte(`{access_token": "myaccesstoken"}`))),
	})
	require.Error(t, err)

	accessToken, err := getAccessTokenFromResponse(&http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader([]byte(`{"access_token": "myaccesstoken"}`))),
	})
	require.NoError(t, err)
	require.Equal(t, "myaccesstoken", accessToken)
}

func TestBTPClientRequestToken(t *testing.T) {
	t.Run("FailBuildRequest", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{})
		client := BTPClient{
			tokenURL:     "://bad-url",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			hc:           mockedHTTPClient,
		}
		err := client.RequestToken()
		require.Error(t, err)
	})

	t.Run("FailRequestSend", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{err: fmt.Errorf("http do failed")}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			hc:           mockedHTTPClient,
		}

		err := client.RequestToken()
		require.ErrorContains(t, err, "http do failed")
	})

	t.Run("InvalidResponse", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusBadGateway}}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			hc:           mockedHTTPClient,
		}

		err := client.RequestToken()
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	})

	t.Run("Valid", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte(`{"access_token":"myaccesstoken"}`)))}}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			hc:           mockedHTTPClient,
		}

		require.Nil(t, client.RequestToken())
		require.Equal(t, "myaccesstoken", client.accessToken)
	})
}

func TestBTPClientUpdateResource(t *testing.T) {
	t.Run("NoAccessToken", func(t *testing.T) {
		client := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
		require.ErrorIs(t, client.UpdateIflowResource([]byte(`data`), Iflow{}, Script{}), ErrNoAccessToken)
	})

	t.Run("NoCSRFToken", func(t *testing.T) {
		client := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		require.ErrorIs(t, client.UpdateIflowResource([]byte(`data`), Iflow{}, Script{}), ErrNoCSRFToken)
	})

	t.Run("FailBuildRequest", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{})
		client := NewBTPClient(mockedHTTPClient, ttokenURL, tapiBadURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		client.csrfToken = "mycsrftoken"
		require.Error(t, client.UpdateIflowResource([]byte(`data`), Iflow{}, Script{}))
	})

	t.Run("FailHttpDo", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{err: fmt.Errorf("http do send")}})
		client := NewBTPClient(mockedHTTPClient, ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		client.csrfToken = "mycsrftoken"
		require.ErrorContains(t, client.UpdateIflowResource([]byte(`data`), Iflow{ID: "iid", Version: "iversion"}, Script{ID: "sid", Type: "stype"}), "http do send")
	})

	t.Run("FailInvalidResponseStatus", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(bytes.NewReader([]byte(`{"message":"error cause"}`)))}}})
		client := NewBTPClient(mockedHTTPClient, ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		client.csrfToken = "mycsrftoken"
		require.ErrorIs(t, client.UpdateIflowResource([]byte(`data`), Iflow{ID: "iid", Version: "iversion"}, Script{ID: "sid", Type: "stype"}), ErrUnexpectedStatusCode)
	})
	t.Run("Valid", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusCreated}}})
		client := NewBTPClient(mockedHTTPClient, ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		client.csrfToken = "mycsrftoken"
		require.Nil(t, client.UpdateIflowResource([]byte(`data`), Iflow{ID: "iid", Version: "iversion"}, Script{ID: "sid", Type: "stype"}))
	})
}

func TestBTPClientFetchCSRFToken(t *testing.T) {
	t.Run("NoAccessToken", func(t *testing.T) {
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
		}
		require.ErrorIs(t, client.FetchCSRFToken(), ErrNoAccessToken)
	})

	t.Run("FailBuildRequest", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			accessToken:  "",
			hc:           mockedHTTPClient,
		}
		require.Error(t, client.FetchCSRFToken())
	})

	t.Run("FailRequestBuild", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "://bad-url",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			accessToken:  "myaccesstoken",
			hc:           mockedHTTPClient,
		}
		require.Error(t, client.FetchCSRFToken())
	})

	t.Run("FailRequestSend", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{err: fmt.Errorf("http do send")}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			accessToken:  "myaccesstoken",
			hc:           mockedHTTPClient,
		}
		require.ErrorContains(t, client.FetchCSRFToken(), "http do send")
	})

	t.Run("InvalidResponse", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusBadGateway}}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			accessToken:  "myaccesstoken",
			hc:           mockedHTTPClient,
		}
		require.ErrorIs(t, client.FetchCSRFToken(), ErrUnexpectedStatusCode)
	})

	t.Run("CSRFNotSet", func(t *testing.T) {
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusOK}}})
		client := BTPClient{
			tokenURL:     "https://itevia.com/oauth/token",
			apiURL:       "https://api.itevia.com",
			clientID:     "clientid",
			clientSecret: "clientsecret",
			accessToken:  "myaccesstoken",
			hc:           mockedHTTPClient,
		}
		require.ErrorIs(t, client.FetchCSRFToken(), ErrNoCSRFToken)
	})

	t.Run("Valid", func(t *testing.T) {
		header := http.Header{}
		header.Add(xcsrfToken, "mycsrftoken")
		mockedHTTPClient := newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusOK, Header: header}}})
		client := NewBTPClient(mockedHTTPClient, "https://itevia.com/oauth/token", "https://api.itevia.com", "clientid", "clientsecret")
		client.accessToken = "myaccesstoken"
		client.hc = mockedHTTPClient
		require.Nil(t, client.FetchCSRFToken())
		require.Equal(t, "mycsrftoken", client.csrfToken)
	})
}

type mockedResponse struct {
	err error
	res *http.Response
}

type httpClientMock struct {
	responses []mockedResponse
}

func (c *httpClientMock) Do(req *http.Request) (*http.Response, error) {
	if len(c.responses) == 0 {
		panic("unexpected call to mocked http client")
	}
	res := c.responses[0]
	c.responses = c.responses[1:len(c.responses)]
	if res.err != nil {
		return nil, res.err
	}
	return res.res, nil
}

func newMockedHTTPClient(responses []mockedResponse) *httpClientMock {
	return &httpClientMock{
		responses: responses,
	}
}

func TestBuildDownloadArtifactRequest(t *testing.T) {
	_, err := buildDownloadArtifactRequest(tapiBadURL, Artifact{ID: "x", Version: "active"}, "myaccesstoken")
	require.Error(t, err)
	request, err := buildDownloadArtifactRequest(tapiURL, Artifact{ID: "x", Package: "p", Version: "active"}, "myaccesstoken")
	require.NoError(t, err)
	require.Equal(t, http.MethodGet, request.Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='x',Version='active')/$value", request.URL.RequestURI())
	require.Equal(t, "Bearer myaccesstoken", request.Header.Get("Authorization"))
}

func TestBTPClientDownloadArtifact(t *testing.T) {
	artifact := Artifact{ID: "iid", Package: "pkg", Version: "active"}
	t.Run("NoAccessToken", func(t *testing.T) {
		client := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
		_, err := client.DownloadArtifact(artifact)
		require.ErrorIs(t, err, ErrNoAccessToken)
	})
	t.Run("FailBuildRequest", func(t *testing.T) {
		client := NewBTPClient(newMockedHTTPClient(nil), ttokenURL, tapiBadURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		_, err := client.DownloadArtifact(artifact)
		require.Error(t, err)
	})
	t.Run("FailHttpDo", func(t *testing.T) {
		client := NewBTPClient(newMockedHTTPClient([]mockedResponse{{err: fmt.Errorf("http do send")}}), ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		_, err := client.DownloadArtifact(artifact)
		require.ErrorContains(t, err, "http do send")
	})
	t.Run("FailInvalidResponseStatus", func(t *testing.T) {
		client := NewBTPClient(newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader([]byte(`not found`)))}}}), ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		_, err := client.DownloadArtifact(artifact)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.ErrorContains(t, err, "not found")
	})
	t.Run("Valid", func(t *testing.T) {
		client := NewBTPClient(newMockedHTTPClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte(`zipdata`)))}}}), ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		data, err := client.DownloadArtifact(artifact)
		require.NoError(t, err)
		require.Equal(t, []byte(`zipdata`), data)
	})
}

func TestBuildUpdateArtifactRequest(t *testing.T) {
	artifact := Artifact{ID: "x", Package: "p", Version: "1.0.3"}
	_, err := buildUpdateArtifactRequest(tapiBadURL, artifact, "My \"X\"", []byte("zipdata"), "myaccesstoken", "mycsrftoken")
	require.Error(t, err)
	request, err := buildUpdateArtifactRequest(tapiURL, artifact, "My \"X\"", []byte("zipdata"), "myaccesstoken", "mycsrftoken")
	require.NoError(t, err)
	require.Equal(t, http.MethodPut, request.Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='x',Version='active')", request.URL.RequestURI())
	require.Equal(t, "Bearer myaccesstoken", request.Header.Get("Authorization"))
	require.Equal(t, "mycsrftoken", request.Header.Get(xcsrfToken))
	require.Equal(t, "application/json", request.Header.Get("Content-Type"))
	body, err := io.ReadAll(request.Body)
	require.NoError(t, err)
	var payload map[string]string
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, map[string]string{"Name": "My \"X\"", "ArtifactContent": base64.StdEncoding.EncodeToString([]byte("zipdata"))}, payload)
}

func TestBTPClientUploadArtifact(t *testing.T) {
	artifact := Artifact{ID: "iid", Package: "pkg", Version: "active"}
	newClient := func(responses []mockedResponse) *BTPClient {
		client := NewBTPClient(newMockedHTTPClient(responses), ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		client.csrfToken = "mycsrftoken"
		return client
	}
	t.Run("NoAccessToken", func(t *testing.T) {
		client := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
		require.ErrorIs(t, client.UploadArtifact(artifact, "name", []byte("zip")), ErrNoAccessToken)
	})
	t.Run("NoCSRFToken", func(t *testing.T) {
		client := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
		client.accessToken = "myaccesstoken"
		require.ErrorIs(t, client.UploadArtifact(artifact, "name", []byte("zip")), ErrNoCSRFToken)
	})
	t.Run("FailBuildRequest", func(t *testing.T) {
		client := newClient(nil)
		client.apiURL = tapiBadURL
		require.Error(t, client.UploadArtifact(artifact, "name", []byte("zip")))
	})
	t.Run("FailHttpDo", func(t *testing.T) {
		client := newClient([]mockedResponse{{err: fmt.Errorf("http do send")}})
		require.ErrorContains(t, client.UploadArtifact(artifact, "name", []byte("zip")), "http do send")
	})
	t.Run("FailInvalidResponseStatus", func(t *testing.T) {
		client := newClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusLocked, Body: io.NopCloser(bytes.NewReader([]byte(`locked by another user`)))}}})
		err := client.UploadArtifact(artifact, "name", []byte("zip"))
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.ErrorContains(t, err, "locked by another user")
	})
	t.Run("Valid", func(t *testing.T) {
		client := newClient([]mockedResponse{{res: &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(nil))}}})
		require.NoError(t, client.UploadArtifact(artifact, "name", []byte("zip")))
	})
}

func TestBTPClientGetAll(t *testing.T) {
	const first = tapiURL + "/api/v1/IntegrationPackages"
	page := func(next string, ids ...string) string {
		results := make([]string, 0, len(ids))
		for _, id := range ids {
			results = append(results, fmt.Sprintf(`{"Id":%q}`, id))
		}
		nextField := ""
		if next != "" {
			nextField = fmt.Sprintf(`,"__next":%q`, next)
		}
		return fmt.Sprintf(`{"d":{"results":[%s]%s}}`, strings.Join(results, ","), nextField)
	}
	ids := func(raws []json.RawMessage) []string {
		out := make([]string, 0, len(raws))
		for _, raw := range raws {
			var item struct{ Id string }
			require.NoError(t, json.Unmarshal(raw, &item))
			out = append(out, item.Id)
		}
		return out
	}

	t.Run("one page", func(t *testing.T) {
		client, hc := newE2EClient(response(http.StatusOK, page("", "A", "B")))
		results, status, err := client.getAll(first)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, []string{"A", "B"}, ids(results))
		require.Len(t, hc.requests, 1)
		require.Equal(t, "/api/v1/IntegrationPackages", hc.requests[0].URL.RequestURI())
		require.Equal(t, "Bearer myaccesstoken", hc.requests[0].Header.Get("Authorization"))
		require.Empty(t, hc.requests[0].Header.Get(xcsrfToken))
	})

	t.Run("empty page", func(t *testing.T) {
		client, _ := newE2EClient(response(http.StatusOK, `{"d":{"results":[]}}`))
		results, _, err := client.getAll(first)
		require.NoError(t, err)
		require.Empty(t, results)
	})

	t.Run("absolute next", func(t *testing.T) {
		client, hc := newE2EClient(
			response(http.StatusOK, page(first+"?$skiptoken=2", "A")),
			response(http.StatusOK, page("", "B")),
		)
		results, _, err := client.getAll(first)
		require.NoError(t, err)
		require.Equal(t, []string{"A", "B"}, ids(results))
		require.Len(t, hc.requests, 2)
		require.Equal(t, "/api/v1/IntegrationPackages?$skiptoken=2", hc.requests[1].URL.RequestURI())
	})

	t.Run("relative next", func(t *testing.T) {
		client, hc := newE2EClient(
			response(http.StatusOK, page("IntegrationPackages?$skiptoken=2", "A")),
			response(http.StatusOK, page("", "B")),
		)
		results, _, err := client.getAll(first)
		require.NoError(t, err)
		require.Equal(t, []string{"A", "B"}, ids(results))
		require.Equal(t, "/api/v1/IntegrationPackages?$skiptoken=2", hc.requests[1].URL.RequestURI())
	})

	t.Run("repeated next", func(t *testing.T) {
		client, _ := newE2EClient(
			response(http.StatusOK, page(first+"?$skiptoken=2", "A")),
			response(http.StatusOK, page(first+"?$skiptoken=2", "B")),
		)
		_, _, err := client.getAll(first)
		require.ErrorContains(t, err, "$skiptoken=2")
	})

	t.Run("unexpected status", func(t *testing.T) {
		client, _ := newE2EClient(response(http.StatusForbidden, `forbidden`))
		_, status, err := client.getAll(first)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Equal(t, http.StatusForbidden, status)
	})

	t.Run("unexpected status on second page", func(t *testing.T) {
		client, _ := newE2EClient(
			response(http.StatusOK, page(first+"?$skiptoken=2", "A")),
			response(http.StatusInternalServerError, `boom`),
		)
		_, status, err := client.getAll(first)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Equal(t, http.StatusInternalServerError, status)
	})

	t.Run("unreadable body", func(t *testing.T) {
		client, _ := newE2EClient(response(http.StatusOK, `not json`))
		_, _, err := client.getAll(first)
		require.Error(t, err)
	})

	t.Run("no access token", func(t *testing.T) {
		client, _ := newE2EClient()
		client.accessToken = ""
		_, _, err := client.getAll(first)
		require.ErrorIs(t, err, ErrNoAccessToken)
	})
}

func TestParseODataDate(t *testing.T) {
	want := time.Date(2020, time.September, 28, 9, 31, 14, 557000000, time.UTC)
	for _, input := range []string{`"1601285474557"`, `"/Date(1601285474557)/"`, `"/Date(1601285474557+0000)/"`, `1601285474557`, `"2020-09-28T09:31:14.557Z"`, `"2020-09-28T11:31:14.557+02:00"`} {
		got, err := parseODataDate(json.RawMessage(input))
		require.NoError(t, err, input)
		require.True(t, want.Equal(got), "%s: got %s", input, got)
		require.Equal(t, time.UTC, got.Location(), input)
	}
	for _, input := range []string{``, `null`, `""`} {
		got, err := parseODataDate(json.RawMessage(input))
		require.NoError(t, err, input)
		require.True(t, got.IsZero(), input)
	}
	for _, input := range []string{`"yesterday"`, `"/Date(abc)/"`, `true`} {
		_, err := parseODataDate(json.RawMessage(input))
		require.Error(t, err, input)
	}
}

func TestArtifactTypes(t *testing.T) {
	require.Equal(t, []ArtifactType{ArtifactTypeIflow, ArtifactTypeValueMapping, ArtifactTypeMessageMapping, ArtifactTypeScriptCollection}, ArtifactTypes())
	require.Equal(t, []string{"iflow", "value-mapping", "message-mapping", "script-collection"}, []string{string(ArtifactTypeIflow), string(ArtifactTypeValueMapping), string(ArtifactTypeMessageMapping), string(ArtifactTypeScriptCollection)})
}

func TestBTPClientListPackages(t *testing.T) {
	body := `{"d":{"results":[
		{"__metadata":{},"Id":"ItePayments","Name":"Itevia Payments","Version":"1.2.0","ModifiedDate":"1601285474557","Description":"x"},
		{"Id":"IteOrders","Name":"Itevia Orders","Version":"1.0.3","ModifiedDate":null}]}}`
	client, hc := newE2EClient(response(http.StatusOK, body), response(http.StatusOK, `{"d":{"results":[{"Id":"X","ModifiedDate":"soon"}]}}`), response(http.StatusUnauthorized, `no`))
	packages, err := client.ListPackages()
	require.NoError(t, err)
	require.Equal(t, []Package{
		{ID: "ItePayments", Name: "Itevia Payments", Version: "1.2.0", Modified: time.UnixMilli(1601285474557).UTC()},
		{ID: "IteOrders", Name: "Itevia Orders", Version: "1.0.3"},
	}, packages)
	require.Equal(t, "/api/v1/IntegrationPackages", hc.requests[0].URL.RequestURI())

	_, err = client.ListPackages()
	require.ErrorContains(t, err, "X")
	require.ErrorContains(t, err, "soon")
	_, err = client.ListPackages()
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
}

func TestBTPClientListPackageArtifacts(t *testing.T) {
	collections := map[ArtifactType]string{
		ArtifactTypeIflow:            "IntegrationDesigntimeArtifacts",
		ArtifactTypeValueMapping:     "ValueMappingDesigntimeArtifacts",
		ArtifactTypeMessageMapping:   "MessageMappingDesigntimeArtifacts",
		ArtifactTypeScriptCollection: "ScriptCollectionDesigntimeArtifacts",
	}
	for kind, collection := range collections {
		t.Run(string(kind), func(t *testing.T) {
			body := `{"d":{"results":[{"__metadata":{},"Id":"Art_1","Name":"Art 1","Version":"1.0.7","PackageId":"Other"}]}}`
			client, hc := newE2EClient(response(http.StatusOK, body))
			artifacts, err := client.ListPackageArtifacts("ItePayments", kind)
			require.NoError(t, err)
			require.Equal(t, []PackageArtifact{{PackageID: "ItePayments", Type: kind, ID: "Art_1", Name: "Art 1", Version: "1.0.7"}}, artifacts)
			require.Equal(t, "/api/v1/IntegrationPackages('ItePayments')/"+collection, hc.requests[0].URL.RequestURI())
		})
	}

	t.Run("escaped package id", func(t *testing.T) {
		client, hc := newE2EClient(response(http.StatusOK, `{"d":{"results":[]}}`))
		artifacts, err := client.ListPackageArtifacts("it's a/b", ArtifactTypeIflow)
		require.NoError(t, err)
		require.Empty(t, artifacts)
		require.Equal(t, "/api/v1/IntegrationPackages('it%27%27s%20a%2Fb')/IntegrationDesigntimeArtifacts", hc.requests[0].URL.RequestURI())
	})

	t.Run("unknown package", func(t *testing.T) {
		client, _ := newE2EClient(response(http.StatusNotFound, `not found`))
		_, err := client.ListPackageArtifacts("Missing", ArtifactTypeIflow)
		require.ErrorIs(t, err, ErrPackageNotFound)
		require.ErrorContains(t, err, "Missing")
	})

	t.Run("forbidden", func(t *testing.T) {
		client, _ := newE2EClient(response(http.StatusForbidden, `forbidden`))
		_, err := client.ListPackageArtifacts("A", ArtifactTypeValueMapping)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.NotErrorIs(t, err, ErrPackageNotFound)
	})

	t.Run("unknown type", func(t *testing.T) {
		client, _ := newE2EClient()
		_, err := client.ListPackageArtifacts("A", ArtifactType("mapping"))
		require.ErrorIs(t, err, ErrUnknownArtifactType)
	})
}

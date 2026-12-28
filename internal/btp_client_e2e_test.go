package internal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// recordingHTTPClient answers with the given responses and records the requests.
type recordingHTTPClient struct {
	responses []mockedResponse
	requests  []*http.Request
	bodies    []string
}

func (c *recordingHTTPClient) Do(req *http.Request) (*http.Response, error) {
	c.requests = append(c.requests, req)
	body := ""
	if req.Body != nil {
		data, _ := io.ReadAll(req.Body)
		body = string(data)
	}
	c.bodies = append(c.bodies, body)
	if len(c.responses) == 0 {
		panic("unexpected call to recording http client")
	}
	res := c.responses[0]
	c.responses = c.responses[1:]
	return res.res, res.err
}

func response(status int, body string) mockedResponse {
	return mockedResponse{res: &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader([]byte(body)))}}
}

func newE2EClient(responses ...mockedResponse) (*BTPClient, *recordingHTTPClient) {
	hc := &recordingHTTPClient{responses: responses}
	client := NewBTPClient(hc, ttokenURL, tapiURL, tclientID, tclientSecret)
	client.accessToken = "myaccesstoken"
	client.csrfToken = "mycsrftoken"
	return client, hc
}

func TestBuildAPIRequest(t *testing.T) {
	_, err := buildAPIRequest(http.MethodGet, tapiBadURL, nil, "at", "")
	require.Error(t, err)

	read, err := buildAPIRequest(http.MethodGet, tapiURL+"/api/v1/x", nil, "at", "")
	require.NoError(t, err)
	require.Equal(t, "Bearer at", read.Header.Get("Authorization"))
	require.Equal(t, "application/json", read.Header.Get("Accept"))
	require.Empty(t, read.Header.Get(xcsrfToken))
	require.Empty(t, read.Header.Get("Content-Type"))
	require.Nil(t, read.Body)

	write, err := buildAPIRequest(http.MethodPut, tapiURL+"/api/v1/x", []byte(`{}`), "at", "csrf")
	require.NoError(t, err)
	require.Equal(t, "csrf", write.Header.Get(xcsrfToken))
	require.Equal(t, "application/json", write.Header.Get("Content-Type"))
}

func TestBTPClientE2ETokens(t *testing.T) {
	noToken := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
	_, err := noToken.ArtifactExists("x")
	require.ErrorIs(t, err, ErrNoAccessToken)

	noCSRF := NewBTPClient(nil, ttokenURL, tapiURL, tclientID, tclientSecret)
	noCSRF.accessToken = "at"
	require.ErrorIs(t, noCSRF.DeployArtifact("x"), ErrNoCSRFToken)
	require.ErrorIs(t, noCSRF.CreateArtifact("x", "x", "p", nil), ErrNoCSRFToken)
	require.ErrorIs(t, noCSRF.SetConfiguration("x", Configuration{Key: "k"}), ErrNoCSRFToken)

	client, _ := newE2EClient(mockedResponse{err: fmt.Errorf("http do send")})
	_, err = client.ArtifactExists("x")
	require.ErrorContains(t, err, "http do send")

	client, _ = newE2EClient()
	client.apiURL = tapiBadURL
	_, err = client.ArtifactExists("x")
	require.Error(t, err)
}

func TestBTPClientArtifactExists(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusOK, `{}`), response(http.StatusNotFound, `{"error":{}}`), response(http.StatusForbidden, `forbidden`))
	exists, err := client.ArtifactExists("MyIflow_E2E")
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, http.MethodGet, hc.requests[0].Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='MyIflow_E2E',Version='active')", hc.requests[0].URL.RequestURI())
	require.Equal(t, "Bearer myaccesstoken", hc.requests[0].Header.Get("Authorization"))

	exists, err = client.ArtifactExists("MyIflow_E2E")
	require.NoError(t, err)
	require.False(t, exists)

	_, err = client.ArtifactExists("MyIflow_E2E")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.ErrorContains(t, err, "403 - forbidden")
}

func TestBTPClientCreateArtifact(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusCreated, `{}`), response(http.StatusBadRequest, `bad package`))
	require.NoError(t, client.CreateArtifact("MyIflow_E2E", "MyIflow_E2E", "MyPackageE2E", []byte("zipdata")))
	req := hc.requests[0]
	require.Equal(t, http.MethodPost, req.Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts", req.URL.RequestURI())
	require.Equal(t, "mycsrftoken", req.Header.Get(xcsrfToken))
	require.Equal(t, "application/json", req.Header.Get("Content-Type"))
	var payload map[string]string
	require.NoError(t, json.Unmarshal([]byte(hc.bodies[0]), &payload))
	require.Equal(t, map[string]string{
		"Name": "MyIflow_E2E", "Id": "MyIflow_E2E", "PackageId": "MyPackageE2E",
		"ArtifactContent": base64.StdEncoding.EncodeToString([]byte("zipdata")),
	}, payload)

	err := client.CreateArtifact("MyIflow_E2E", "MyIflow_E2E", "MyPackageE2E", []byte("zipdata"))
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.ErrorContains(t, err, "bad package")
}

func TestBTPClientListConfigurations(t *testing.T) {
	body := `{"d":{"results":[
		{"__metadata":{},"ParameterKey":"entrypoint_address","ParameterValue":"/api/mock1","DataType":"xsd:string","Description":null},
		{"ParameterKey":"timeout","ParameterValue":"30","DataType":"xsd:integer"}]}}`
	client, hc := newE2EClient(response(http.StatusOK, body), response(http.StatusNotFound, `not found`), response(http.StatusOK, `not json`))
	configurations, err := client.ListConfigurations("MyIflow_E2E", "active")
	require.NoError(t, err)
	require.Equal(t, []Configuration{
		{Key: "entrypoint_address", Value: "/api/mock1", DataType: "xsd:string"},
		{Key: "timeout", Value: "30", DataType: "xsd:integer"},
	}, configurations)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='MyIflow_E2E',Version='active')/Configurations", hc.requests[0].URL.RequestURI())

	_, err = client.ListConfigurations("MyIflow_E2E", "active")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	_, err = client.ListConfigurations("MyIflow_E2E", "active")
	require.Error(t, err)
}

func TestBTPClientSetConfiguration(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusAccepted, ``), response(http.StatusNotFound, `Parameter key 'x' not found.`))
	require.NoError(t, client.SetConfiguration("MyIflow_E2E", Configuration{Key: "api_address", Value: "https://mock", DataType: "xsd:string"}))
	req := hc.requests[0]
	require.Equal(t, http.MethodPut, req.Method)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='MyIflow_E2E',Version='active')/$links/Configurations('api_address')", req.URL.RequestURI())
	require.Equal(t, "mycsrftoken", req.Header.Get(xcsrfToken))
	require.JSONEq(t, `{"ParameterValue":"https://mock","DataType":"xsd:string"}`, hc.bodies[0])

	err := client.SetConfiguration("MyIflow_E2E", Configuration{Key: "x"})
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.ErrorContains(t, err, "Parameter key 'x' not found.")
}

func TestBTPClientDeployArtifact(t *testing.T) {
	client, hc := newE2EClient(response(http.StatusAccepted, `e702a640-3f2f-457a-78d5-f916c4a2530d`), response(http.StatusForbidden, `no deploy rights`))
	require.NoError(t, client.DeployArtifact("MyIflow_E2E"))
	req := hc.requests[0]
	require.Equal(t, http.MethodPost, req.Method)
	require.Equal(t, "/api/v1/DeployIntegrationDesigntimeArtifact?Id='MyIflow_E2E'&Version='active'", req.URL.RequestURI())
	require.Equal(t, "mycsrftoken", req.Header.Get(xcsrfToken))

	err := client.DeployArtifact("MyIflow_E2E")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	require.ErrorContains(t, err, "no deploy rights")
}

func TestBTPClientRuntimeArtifact(t *testing.T) {
	started := `{"d":{"__metadata":{},"Id":"MyIflow_E2E","Version":"1.0.0","Name":"My iFlow E2E","Type":"INTEGRATION_FLOW","DeployedBy":"someone","DeployedOn":"2026-12-04T13:29:44.114","Status":"STARTED","ErrorInformation":{"__deferred":{}}}}`
	notFound := `<?xml version="1.0" encoding="UTF-8"?><error><code>Not Found</code></error>`
	client, hc := newE2EClient(response(http.StatusOK, started), response(http.StatusNotFound, notFound), response(http.StatusInternalServerError, `boom`))
	runtime, found, err := client.RuntimeArtifact("MyIflow_E2E")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, RuntimeArtifact{ID: "MyIflow_E2E", Version: "1.0.0", Name: "My iFlow E2E", Type: "INTEGRATION_FLOW",
		Status: "STARTED", DeployedBy: "someone", DeployedOn: "2026-12-04T13:29:44.114"}, runtime)
	require.Equal(t, http.MethodGet, hc.requests[0].Method)
	require.Equal(t, "/api/v1/IntegrationRuntimeArtifacts('MyIflow_E2E')", hc.requests[0].URL.RequestURI())

	_, found, err = client.RuntimeArtifact("MyIflow_E2E")
	require.NoError(t, err)
	require.False(t, found)

	_, _, err = client.RuntimeArtifact("MyIflow_E2E")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)

	client, hc = newE2EClient(response(http.StatusNotFound, notFound), response(http.StatusNoContent, ``), response(http.StatusOK, `{"d":{"results":[]}}`))
	_, _, err = client.RuntimeArtifact("It's")
	require.NoError(t, err)
	_, err = client.RuntimeErrorInformation("It's")
	require.NoError(t, err)
	_, err = client.ServiceEndpoints("It's")
	require.NoError(t, err)
	require.Equal(t, "/api/v1/IntegrationRuntimeArtifacts('It%27%27s')", hc.requests[0].URL.RequestURI())
	require.Equal(t, "/api/v1/IntegrationRuntimeArtifacts('It%27%27s')/ErrorInformation/$value", hc.requests[1].URL.RequestURI())
	require.Equal(t, "/api/v1/ServiceEndpoints?$filter=Name%20eq%20'It%27%27s'&$expand=EntryPoints", hc.requests[2].URL.RequestURI())
}

func TestBTPClientRuntimeErrorInformation(t *testing.T) {
	errorBody := `{"message":{"subsystemName":"CONTENT","messageId":"InstanceError","messageText":""},"parameter":["{\"message\":\"EXCEPTION\",\"childMessageInstances\":[{\"message\":\"CAUSE\",\"childMessageInstances\":[{\"message\":\"CAUSE\",\"parameters\":[\"DuplicateConsumerException: Http Address '/api/mock1' already registered for another iflow 'APIRestFlow'\"]}],\"parameters\":[\"ResolveEndpointFailedException: Failed to resolve endpoint\"]}]}"]}`
	client, hc := newE2EClient(response(http.StatusOK, errorBody), response(http.StatusNoContent, ``), response(http.StatusNotFound, `nope`))
	message, err := client.RuntimeErrorInformation("MyIflow_E2E")
	require.NoError(t, err)
	require.Equal(t, "DuplicateConsumerException: Http Address '/api/mock1' already registered for another iflow 'APIRestFlow'", message)
	require.Equal(t, "/api/v1/IntegrationRuntimeArtifacts('MyIflow_E2E')/ErrorInformation/$value", hc.requests[0].URL.RequestURI())

	message, err = client.RuntimeErrorInformation("MyIflow_E2E")
	require.NoError(t, err)
	require.Empty(t, message)

	_, err = client.RuntimeErrorInformation("MyIflow_E2E")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
}

func TestParseRuntimeError(t *testing.T) {
	require.Equal(t, "not json", parseRuntimeError([]byte(" not json\n")))
	require.Equal(t, `{"parameter":[]}`, parseRuntimeError([]byte(`{"parameter":[]}`)))
	require.Equal(t, `{"message":"EXCEPTION ... [truncated]`,
		parseRuntimeError([]byte(`{"parameter":["{\"message\":\"EXCEPTION ... [truncated]"]}`)), "a truncated tree is kept as is")
	require.Equal(t, "Deployment failed; a; b",
		parseRuntimeError([]byte(`{"message":{"messageText":"Deployment failed"},"parameter":["{\"parameters\":[\"top\"],\"childMessageInstances\":[{\"parameters\":[\"a\"]},{\"parameters\":[\"b\"]}]}"]}`)),
		"siblings at the deepest level are all kept, after the message text")
}

func TestParseRuntimeErrorTruncatedTree(t *testing.T) {
	body := func(messageText string, trees ...string) []byte {
		data, err := json.Marshal(map[string]any{
			"message":   map[string]string{"subsystemName": "CONTENT", "messageId": "InstanceError", "messageText": messageText},
			"parameter": trees,
		})
		require.NoError(t, err)
		return data
	}
	// Shape captured on a tenant: the tree is cut inside the outer parameters.
	captured := `{"message":"POLL_FAILED","childMessageInstances":[{"message":"EXCEPTION","childMessageInstances":[{"message":"CAUSE","childMessageInstances":[{"message":"CAUSE","parameters":["java.lang.IllegalStateException: Authentication failed: authentication server returned 401"]}],"parameters":["java.lang.IllegalStateException: Token read failed: "]}],"parameters":["javax.jms.JMSException: Token read failed: "]}],"parameters":["amqpwss://broker.example: ... [truncated]`
	require.Equal(t, "java.lang.IllegalStateException: Authentication failed: authentication server returned 401 (truncated by the tenant)",
		parseRuntimeError(body("", captured)))

	require.Equal(t, "a (truncated by the tenant); b (truncated by the tenant)",
		parseRuntimeError(body("", `{"childMessageInstances":[{"parameters":["a","b"]}],"parameters":["top ... [trunc`)),
		"every string of the deepest parameters is kept")
	require.Equal(t, "Deployment failed; top (truncated by the tenant)",
		parseRuntimeError(body("Deployment failed", `{"message":"x","parameters":["top"],"childMessageInstances":[{"message":"cut`)),
		"the deepest readable parameters are kept when deeper ones are cut, after the message text")
	truncated := `{"message":"EXCEPTION","childMessageInstances":[{"message":"CA`
	require.Equal(t, truncated, parseRuntimeError(body("", truncated)), "a truncated tree without readable parameters is kept as is")
}

func TestBTPClientServiceEndpoints(t *testing.T) {
	body := `{"d":{"results":[
		{"Name":"MyIflow_E2E","Id":"MyIflow_E2E$endpointAddress=apispike","Protocol":"REST","EntryPoints":{"results":[{"Name":"MyIflow_E2E","Url":"https://rt.example/http/api/spike","Type":"PROD"}]}},
		{"Name":"MyIflow_E2E","Id":"MyIflow_E2E$endpointAddress=S4","Protocol":"SOAP","EntryPoints":{"results":[{"Url":"https://rt.example/cxf/S4"}]}}]}}`
	client, hc := newE2EClient(response(http.StatusOK, body), response(http.StatusOK, `{"d":{"results":[]}}`), response(http.StatusBadRequest, `bad filter`))
	urls, err := client.ServiceEndpoints("MyIflow_E2E")
	require.NoError(t, err)
	require.Equal(t, []EntryPoint{
		{Protocol: "REST", URL: "https://rt.example/http/api/spike"},
		{Protocol: "SOAP", URL: "https://rt.example/cxf/S4"},
	}, urls)
	require.Equal(t, "/api/v1/ServiceEndpoints?$filter=Name%20eq%20'MyIflow_E2E'&$expand=EntryPoints", hc.requests[0].URL.RequestURI())

	urls, err = client.ServiceEndpoints("MyIflow_E2E")
	require.NoError(t, err)
	require.NotNil(t, urls)
	require.Empty(t, urls)

	_, err = client.ServiceEndpoints("MyIflow_E2E")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
}

func TestBTPClientDesigntimeArtifact(t *testing.T) {
	body := `{"d":{"__metadata":{"type":"com.sap.hci.api.IntegrationDesigntimeArtifact"},
		"Id":"MyIflow","Version":"1.0.1","PackageId":"MyPackage","Name":"My iFlow","Description":"",
		"Sender":"","Receiver":"","CreatedBy":"someone@example.com","CreatedAt":"1796836021430",
		"ModifiedBy":"sb-technical-user","ModifiedAt":"1797329163890","ArtifactContent":null,"Comment":null,
		"Configurations":{"__deferred":{"uri":"x"}},"Resources":{"__deferred":{"uri":"x"}}}}`
	client, hc := newE2EClient(response(http.StatusOK, body), response(http.StatusOK, `{"d":{"Id":"X","Version":"1.0.0","Description":null,"CreatedAt":null}}`),
		response(http.StatusNotFound, `not found`), response(http.StatusBadGateway, `down`))

	info, found, err := client.DesigntimeArtifact("MyIflow", "active")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, DesigntimeInfo{
		ID: "MyIflow", Version: "1.0.1", PackageID: "MyPackage", Name: "My iFlow",
		CreatedBy: "someone@example.com", CreatedAt: time.UnixMilli(1796836021430).UTC(),
		ModifiedBy: "sb-technical-user", ModifiedAt: time.UnixMilli(1797329163890).UTC(),
	}, info)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='MyIflow',Version='active')", hc.requests[0].URL.RequestURI())

	info, found, err = client.DesigntimeArtifact("It's", "1.0.0")
	require.NoError(t, err)
	require.True(t, found)
	require.Empty(t, info.Description)
	require.True(t, info.CreatedAt.IsZero())
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='It%27%27s',Version='1.0.0')", hc.requests[1].URL.RequestURI())

	_, found, err = client.DesigntimeArtifact("Unknown", "active")
	require.NoError(t, err)
	require.False(t, found)

	_, _, err = client.DesigntimeArtifact("MyIflow", "active")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
}

func TestBTPClientListResources(t *testing.T) {
	body := `{"d":{"results":[
		{"__metadata":{},"Name":"mapping.xsl","ResourceType":"xslt","ReferencedResourceType":null,"ResourceSize":"4044","ResourceSizeUnit":"Bytes","ResourceContent":null},
		{"Name":"Proxy.wsdl","ResourceType":"wsdl","ReferencedResourceType":"wsdl","ResourceSize":"37614","ResourceSizeUnit":"Bytes"}]}}`
	client, hc := newE2EClient(response(http.StatusOK, body), response(http.StatusNotFound, `not found`), response(http.StatusOK, `not json`))
	resources, err := client.ListResources("MyIflow", "1.0.3")
	require.NoError(t, err)
	require.Equal(t, []Resource{
		{Name: "mapping.xsl", Type: "xslt", Size: "4044", SizeUnit: "Bytes"},
		{Name: "Proxy.wsdl", Type: "wsdl", ReferencedType: "wsdl", Size: "37614", SizeUnit: "Bytes"},
	}, resources)
	require.Equal(t, "/api/v1/IntegrationDesigntimeArtifacts(Id='MyIflow',Version='1.0.3')/Resources", hc.requests[0].URL.RequestURI())

	_, err = client.ListResources("MyIflow", "active")
	require.ErrorIs(t, err, ErrUnexpectedStatusCode)
	_, err = client.ListResources("MyIflow", "active")
	require.Error(t, err)
}

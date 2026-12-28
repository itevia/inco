package internal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	tokenURLGrantType   = "%s?grant_type=client_credentials"
	fetchCSRFTokenURL   = "%s/api/v1/"
	downloadArtifactURL = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='%s')/$value"
	updateArtifactURL   = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='active')"
	contentType         = "Content-Type"
	applicationJSON     = "application/json"
	xcsrfToken          = "x-csrf-token"
	xcsrfFetch          = "fetch"
)

var (
	ErrUnexpectedStatusCode = errors.New("unexpected status code")
	ErrEmptyAccessToken     = errors.New("empty access token")
	ErrNoAccessToken        = errors.New("no access token")
	ErrNoCSRFToken          = errors.New("no csrf token")
)

func NewBTPClient(httpClient httpClient, tokenURL, apiURL, clientID, clientSecret string) *BTPClient {
	return &BTPClient{
		tokenURL:     tokenURL,
		apiURL:       apiURL,
		clientID:     clientID,
		clientSecret: clientSecret,
		hc:           httpClient,
	}
}

// IArtifactDownloader downloads Integration Suite designtime artifacts.
type IArtifactDownloader interface {
	RequestToken() error
	DownloadArtifact(artifact Artifact) ([]byte, error)
}

// IArtifactUploader updates the draft of existing Integration Suite designtime artifacts.
type IArtifactUploader interface {
	RequestToken() error
	FetchCSRFToken() error
	UploadArtifact(artifact Artifact, name string, content []byte) error
}

// IArtifactSyncer downloads the draft of artifacts to compare them before
// updating it.
type IArtifactSyncer interface {
	IArtifactDownloader
	FetchCSRFToken() error
	UploadArtifact(artifact Artifact, name string, content []byte) error
}

var _ IArtifactSyncer = (*BTPClient)(nil)

type httpClient interface {
	Do(*http.Request) (*http.Response, error)
}

type BTPClient struct {
	tokenURL     string
	apiURL       string
	clientID     string
	clientSecret string
	accessToken  string
	csrfToken    string

	hc httpClient
}

func (c *BTPClient) RequestToken() error {
	req, err := buildOauth2AuthRequest(c.tokenURL, c.clientID, c.clientSecret)
	if err != nil {
		return err
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %d - failed to authenticate", ErrUnexpectedStatusCode, res.StatusCode)
	}
	accessToken, err := getAccessTokenFromResponse(res)
	if err != nil {
		return err
	}
	c.accessToken = accessToken
	return nil
}

func (c *BTPClient) FetchCSRFToken() error {
	if c.accessToken == "" {
		return fmt.Errorf("%w: request access token first", ErrNoAccessToken)
	}
	req, err := buildFetchCSRFRequest(c.apiURL, c.accessToken)
	if err != nil {
		return err
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w - %d", ErrUnexpectedStatusCode, res.StatusCode)
	}
	token := res.Header.Get(xcsrfToken)
	if token == "" {
		return fmt.Errorf("%w: not found in xcsrf response header", ErrNoCSRFToken)
	}
	c.csrfToken = token
	return nil
}

// DownloadArtifact downloads the iFlow content (zip) at the artifact version.
func (c *BTPClient) DownloadArtifact(artifact Artifact) ([]byte, error) {
	if c.accessToken == "" {
		return nil, fmt.Errorf("%w: request access token first", ErrNoAccessToken)
	}
	request, err := buildDownloadArtifactRequest(c.apiURL, artifact, c.accessToken)
	if err != nil {
		return nil, err
	}
	res, err := c.hc.Do(request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d - %s", ErrUnexpectedStatusCode, res.StatusCode, body)
	}
	if err != nil {
		return nil, fmt.Errorf("reading artifact content: %w", err)
	}
	return body, nil
}

// UploadArtifact replaces the content of the iFlow draft (active version) with
// the zip content. The artifact version is ignored: only the draft can be updated.
func (c *BTPClient) UploadArtifact(artifact Artifact, name string, content []byte) error {
	if c.accessToken == "" {
		return fmt.Errorf("%w: request access token first", ErrNoAccessToken)
	}
	if c.csrfToken == "" {
		return fmt.Errorf("%w: request csrf token first", ErrNoCSRFToken)
	}
	request, err := buildUpdateArtifactRequest(c.apiURL, artifact, name, content, c.accessToken, c.csrfToken)
	if err != nil {
		return err
	}
	res, err := c.hc.Do(request)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	}
	body, _ := io.ReadAll(res.Body)
	return fmt.Errorf("%w: %d - %s", ErrUnexpectedStatusCode, res.StatusCode, body)
}

// buildOauth2AuthRequest creates http request with BasicAuth authentication.
func buildOauth2AuthRequest(tokenURL, clientID, clientSecret string) (*http.Request, error) {
	url := fmt.Sprintf(tokenURLGrantType, tokenURL)
	request, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(clientID, clientSecret)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request, nil
}

// getAccessTokenFromResponse checks response Status Code and read response Body.
func getAccessTokenFromResponse(res *http.Response) (string, error) {
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w - %d", ErrUnexpectedStatusCode, res.StatusCode)
	}
	body, _ := io.ReadAll(res.Body)
	m := map[string]any{}
	err := json.Unmarshal(body, &m)
	if err != nil {
		return "", err
	}
	accessToken, ok := m["access_token"].(string)
	if !ok {
		return "", ErrEmptyAccessToken
	}
	return accessToken, nil
}

func buildFetchCSRFRequest(apiURL, accessToken string) (*http.Request, error) {
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf(fetchCSRFTokenURL, apiURL), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Add("Authorization", fmt.Sprintf("Bearer %s", accessToken))
	request.Header.Add(xcsrfToken, xcsrfFetch)
	return request, nil
}

func buildDownloadArtifactRequest(apiURL string, artifact Artifact, accessToken string) (*http.Request, error) {
	url := fmt.Sprintf(downloadArtifactURL, apiURL, artifact.ID, artifact.Version)
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Add("Authorization", fmt.Sprintf("Bearer %s", accessToken))
	return request, nil
}

func buildUpdateArtifactRequest(apiURL string, artifact Artifact, name string, content []byte, accessToken, csrfToken string) (*http.Request, error) {
	payload, err := json.Marshal(struct {
		Name            string `json:"Name"`
		ArtifactContent string `json:"ArtifactContent"`
	}{Name: name, ArtifactContent: base64.StdEncoding.EncodeToString(content)})
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf(updateArtifactURL, apiURL, artifact.ID)
	request, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Add(contentType, applicationJSON)
	request.Header.Add(xcsrfToken, csrfToken)
	request.Header.Add("Authorization", fmt.Sprintf("Bearer %s", accessToken))
	return request, nil
}

const (
	designtimeArtifactURL   = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='active')"
	createArtifactURL       = "%s/api/v1/IntegrationDesigntimeArtifacts"
	configurationsURL       = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='%s')/Configurations"
	designtimeVersionURL    = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='%s')"
	resourcesURL            = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='%s')/Resources"
	setConfigurationURL     = "%s/api/v1/IntegrationDesigntimeArtifacts(Id='%s',Version='active')/$links/Configurations('%s')"
	deployArtifactURL       = "%s/api/v1/DeployIntegrationDesigntimeArtifact?Id='%s'&Version='active'"
	runtimeArtifactURL      = "%s/api/v1/IntegrationRuntimeArtifacts('%s')"
	runtimeErrorInfoURL     = "%s/api/v1/IntegrationRuntimeArtifacts('%s')/ErrorInformation/$value"
	serviceEndpointsURL     = "%s/api/v1/ServiceEndpoints?$filter=Name%%20eq%%20'%s'&$expand=EntryPoints"
	acceptHeader            = "Accept"
	authorizationHeader     = "Authorization"
	RuntimeStatusStarted    = "STARTED"
	RuntimeStatusStarting   = "STARTING"
	RuntimeStatusError      = "ERROR"
	runtimeErrorMaxMessages = 5
)

// IE2EDeployer is what `inco e2e deploy` needs from the tenant.
type IE2EDeployer interface {
	RequestToken() error
	FetchCSRFToken() error
	ArtifactExists(id string) (bool, error)
	CreateArtifact(id, name, packageID string, content []byte) error
	UploadArtifact(artifact Artifact, name string, content []byte) error
	ListConfigurations(id, version string) ([]Configuration, error)
	SetConfiguration(id string, configuration Configuration) error
	DeployArtifact(id string) error
	RuntimeArtifact(id string) (RuntimeArtifact, bool, error)
	RuntimeErrorInformation(id string) (string, error)
	ServiceEndpoints(id string) ([]EntryPoint, error)
}

var _ IE2EDeployer = (*BTPClient)(nil)

// Configuration is an externalized parameter of a designtime artifact.
type Configuration struct {
	Key      string `json:"ParameterKey"`
	Value    string `json:"ParameterValue"`
	DataType string `json:"DataType"`
}

// RuntimeArtifact is the deployment state of an artifact. DeployedOn changes
// on every deployment: e2e deploy compares it as is, and the tenant gives it
// in UTC without zone.
type RuntimeArtifact struct {
	ID         string `json:"Id"`
	Version    string `json:"Version"`
	Name       string `json:"Name"`
	Type       string `json:"Type"`
	Status     string `json:"Status"`
	DeployedBy string `json:"DeployedBy"`
	DeployedOn string `json:"DeployedOn"`
}

// EntryPoint is an address at which a deployed artifact receives messages,
// with the protocol of its endpoint (SOAP, REST, ...).
type EntryPoint struct {
	Protocol string
	URL      string
}

// ArtifactExists reports whether the designtime artifact id exists (404 means it does not).
func (c *BTPClient) ArtifactExists(id string) (bool, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(designtimeArtifactURL, c.apiURL, id), nil)
	if err != nil {
		return false, err
	}
	switch status {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, unexpectedStatus(status, body)
}

// CreateArtifact creates the designtime artifact id in package packageID.
func (c *BTPClient) CreateArtifact(id, name, packageID string, content []byte) error {
	payload, err := json.Marshal(struct {
		Name            string `json:"Name"`
		ID              string `json:"Id"`
		PackageID       string `json:"PackageId"`
		ArtifactContent string `json:"ArtifactContent"`
	}{Name: name, ID: id, PackageID: packageID, ArtifactContent: base64.StdEncoding.EncodeToString(content)})
	if err != nil {
		return err
	}
	return c.expect(true, http.MethodPost, fmt.Sprintf(createArtifactURL, c.apiURL), payload, http.StatusCreated, http.StatusOK)
}

// ListConfigurations returns the externalized parameters of id at version.
func (c *BTPClient) ListConfigurations(id, version string) ([]Configuration, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(configurationsURL, c.apiURL, odataKey(id), odataKey(version)), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, unexpectedStatus(status, body)
	}
	var response struct {
		D struct {
			Results []Configuration `json:"results"`
		} `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("reading configurations of %s: %w", id, err)
	}
	return response.D.Results, nil
}

// odataKey escapes a value placed between quotes in an OData key: quotes are
// doubled, then the value is escaped for a URL path.
func odataKey(value string) string {
	return url.PathEscape(strings.ReplaceAll(value, "'", "''"))
}

// DesigntimeInfo is the designtime entity of an iFlow at one version.
type DesigntimeInfo struct {
	ID          string
	Version     string
	PackageID   string
	Name        string
	Description string
	Sender      string
	Receiver    string
	CreatedBy   string
	CreatedAt   time.Time
	ModifiedBy  string
	ModifiedAt  time.Time
}

// Resource is a file of an iFlow as listed by the tenant. Size is kept as the
// tenant gives it.
type Resource struct {
	Name           string `json:"Name"`
	Type           string `json:"ResourceType"`
	ReferencedType string `json:"ReferencedResourceType"`
	Size           string `json:"ResourceSize"`
	SizeUnit       string `json:"ResourceSizeUnit"`
}

// DesigntimeArtifact returns the designtime entity of id at version. It
// reports false when the tenant does not find it.
func (c *BTPClient) DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(designtimeVersionURL, c.apiURL, odataKey(id), odataKey(version)), nil)
	if err != nil {
		return DesigntimeInfo{}, false, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return DesigntimeInfo{}, false, nil
	default:
		return DesigntimeInfo{}, false, unexpectedStatus(status, body)
	}
	var response struct {
		D struct {
			ID          string          `json:"Id"`
			Version     string          `json:"Version"`
			PackageID   string          `json:"PackageId"`
			Name        string          `json:"Name"`
			Description string          `json:"Description"`
			Sender      string          `json:"Sender"`
			Receiver    string          `json:"Receiver"`
			CreatedBy   string          `json:"CreatedBy"`
			CreatedAt   json.RawMessage `json:"CreatedAt"`
			ModifiedBy  string          `json:"ModifiedBy"`
			ModifiedAt  json.RawMessage `json:"ModifiedAt"`
		} `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return DesigntimeInfo{}, false, fmt.Errorf("reading %s (%s): %w", id, version, err)
	}
	d := response.D
	created, err := parseODataDate(d.CreatedAt)
	if err != nil {
		return DesigntimeInfo{}, false, fmt.Errorf("reading creation date of %s: %w", id, err)
	}
	modified, err := parseODataDate(d.ModifiedAt)
	if err != nil {
		return DesigntimeInfo{}, false, fmt.Errorf("reading modification date of %s: %w", id, err)
	}
	return DesigntimeInfo{
		ID: d.ID, Version: d.Version, PackageID: d.PackageID, Name: d.Name,
		Description: d.Description, Sender: d.Sender, Receiver: d.Receiver,
		CreatedBy: d.CreatedBy, CreatedAt: created, ModifiedBy: d.ModifiedBy, ModifiedAt: modified,
	}, true, nil
}

// ListResources returns the resources of id at version.
func (c *BTPClient) ListResources(id, version string) ([]Resource, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(resourcesURL, c.apiURL, odataKey(id), odataKey(version)), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, unexpectedStatus(status, body)
	}
	var response struct {
		D struct {
			Results []Resource `json:"results"`
		} `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("reading resources of %s (%s): %w", id, version, err)
	}
	return response.D.Results, nil
}

// SetConfiguration sets the value of an externalized parameter of the draft of id.
func (c *BTPClient) SetConfiguration(id string, configuration Configuration) error {
	payload, err := json.Marshal(struct {
		ParameterValue string `json:"ParameterValue"`
		DataType       string `json:"DataType"`
	}{ParameterValue: configuration.Value, DataType: configuration.DataType})
	if err != nil {
		return err
	}
	url := fmt.Sprintf(setConfigurationURL, c.apiURL, id, configuration.Key)
	return c.expect(true, http.MethodPut, url, payload, http.StatusAccepted, http.StatusOK, http.StatusNoContent)
}

// DeployArtifact requests the deployment of the draft of id. The tenant
// answers before the deployment is done: see RuntimeArtifact.
func (c *BTPClient) DeployArtifact(id string) error {
	return c.expect(true, http.MethodPost, fmt.Sprintf(deployArtifactURL, c.apiURL, id), nil, http.StatusAccepted, http.StatusOK)
}

// RuntimeArtifact returns the deployment state of id, and false if it is not deployed (404).
func (c *BTPClient) RuntimeArtifact(id string) (RuntimeArtifact, bool, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(runtimeArtifactURL, c.apiURL, odataKey(id)), nil)
	if err != nil {
		return RuntimeArtifact{}, false, err
	}
	if status == http.StatusNotFound {
		return RuntimeArtifact{}, false, nil
	}
	if status != http.StatusOK {
		return RuntimeArtifact{}, false, unexpectedStatus(status, body)
	}
	var response struct {
		D RuntimeArtifact `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return RuntimeArtifact{}, false, fmt.Errorf("reading runtime state of %s: %w", id, err)
	}
	return response.D, true, nil
}

// RuntimeErrorInformation returns the deployment error of id as text, or "" if there is none.
func (c *BTPClient) RuntimeErrorInformation(id string) (string, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(runtimeErrorInfoURL, c.apiURL, odataKey(id)), nil)
	if err != nil {
		return "", err
	}
	switch status {
	case http.StatusNoContent:
		return "", nil
	case http.StatusOK:
		return parseRuntimeError(body), nil
	}
	return "", unexpectedStatus(status, body)
}

// ServiceEndpoints returns every entry point of the deployed artifact id.
func (c *BTPClient) ServiceEndpoints(id string) ([]EntryPoint, error) {
	status, body, err := c.send(false, http.MethodGet, fmt.Sprintf(serviceEndpointsURL, c.apiURL, odataKey(id)), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, unexpectedStatus(status, body)
	}
	var response struct {
		D struct {
			Results []struct {
				Protocol    string `json:"Protocol"`
				EntryPoints struct {
					Results []struct {
						URL string `json:"Url"`
					} `json:"results"`
				} `json:"EntryPoints"`
			} `json:"results"`
		} `json:"d"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("reading service endpoints of %s: %w", id, err)
	}
	entryPoints := []EntryPoint{}
	for _, endpoint := range response.D.Results {
		for _, entryPoint := range endpoint.EntryPoints.Results {
			entryPoints = append(entryPoints, EntryPoint{Protocol: endpoint.Protocol, URL: entryPoint.URL})
		}
	}
	return entryPoints, nil
}

// expect sends the request and fails unless the status is one of ok.
func (c *BTPClient) expect(write bool, method, url string, payload []byte, ok ...int) error {
	status, body, err := c.send(write, method, url, payload)
	if err != nil {
		return err
	}
	for _, s := range ok {
		if status == s {
			return nil
		}
	}
	return unexpectedStatus(status, body)
}

// send checks the tokens (the CSRF token only for a write), sends the request
// and returns the status code and the body.
func (c *BTPClient) send(write bool, method, url string, payload []byte) (int, []byte, error) {
	if c.accessToken == "" {
		return 0, nil, fmt.Errorf("%w: request access token first", ErrNoAccessToken)
	}
	csrf := ""
	if write {
		if c.csrfToken == "" {
			return 0, nil, fmt.Errorf("%w: request csrf token first", ErrNoCSRFToken)
		}
		csrf = c.csrfToken
	}
	request, err := buildAPIRequest(method, url, payload, c.accessToken, csrf)
	if err != nil {
		return 0, nil, err
	}
	res, err := c.hc.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("reading response of %s %s: %w", method, url, err)
	}
	return res.StatusCode, body, nil
}

func unexpectedStatus(status int, body []byte) error {
	return fmt.Errorf("%w: %d - %s", ErrUnexpectedStatusCode, status, bytes.TrimSpace(body))
}

// buildAPIRequest builds a JSON API request. An empty csrfToken means a read:
// no x-csrf-token header. A nil payload means no body.
func buildAPIRequest(method, url string, payload []byte, accessToken, csrfToken string) (*http.Request, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	request.Header.Add(authorizationHeader, fmt.Sprintf("Bearer %s", accessToken))
	request.Header.Add(acceptHeader, applicationJSON)
	if payload != nil {
		request.Header.Add(contentType, applicationJSON)
	}
	if csrfToken != "" {
		request.Header.Add(xcsrfToken, csrfToken)
	}
	return request, nil
}

// runtimeMessage is a node of the message tree in ErrorInformation.
type runtimeMessage struct {
	Message    string           `json:"message"`
	Parameters []string         `json:"parameters"`
	Children   []runtimeMessage `json:"childMessageInstances"`
}

// parseRuntimeError extracts the cause from an ErrorInformation body: each
// entry of "parameter" is a JSON message tree, whose deepest "parameters"
// carry the cause. An entry that is not a valid tree is used as is, and a body
// that cannot be read at all is returned as is.
func parseRuntimeError(body []byte) string {
	var info struct {
		Message struct {
			MessageText string `json:"messageText"`
		} `json:"message"`
		Parameter []string `json:"parameter"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return string(bytes.TrimSpace(body))
	}
	var causes []string
	for _, parameter := range info.Parameter {
		var tree runtimeMessage
		if err := json.Unmarshal([]byte(parameter), &tree); err != nil {
			truncated := truncatedTreeCauses(parameter)
			if len(truncated) == 0 {
				causes = append(causes, parameter)
				continue
			}
			for _, cause := range truncated {
				causes = append(causes, cause+truncatedSuffix)
			}
			continue
		}
		_, deepest := deepestParameters(tree, 0)
		causes = append(causes, deepest...)
	}
	if info.Message.MessageText != "" {
		causes = append([]string{info.Message.MessageText}, causes...)
	}
	if len(causes) == 0 {
		return string(bytes.TrimSpace(body))
	}
	if len(causes) > runtimeErrorMaxMessages {
		causes = causes[:runtimeErrorMaxMessages]
	}
	return strings.Join(causes, "; ")
}

// truncatedSuffix marks a cause read from a message tree cut by the tenant.
const truncatedSuffix = " (truncated by the tenant)"

// truncatedTreeCauses reads a message tree that is not valid JSON, usually
// because the tenant cut it, token by token until the first error. It returns
// the strings of the "parameters" arrays found at the deepest object depth.
func truncatedTreeCauses(tree string) []string {
	decoder := json.NewDecoder(strings.NewReader(tree))
	depth, bestDepth := 0, -1
	var best []string
	// key is the last object key read, and inParameters the depth of the
	// "parameters" array being read (-1 when outside one).
	key, inParameters, expectKey := "", -1, false
	var stack []json.Delim
	for {
		token, err := decoder.Token()
		if err != nil {
			return best
		}
		switch v := token.(type) {
		case json.Delim:
			switch v {
			case '{':
				depth++
				stack = append(stack, v)
				expectKey = true
				continue
			case '[':
				if key == "parameters" && len(stack) > 0 && stack[len(stack)-1] == '{' {
					inParameters = depth
				}
				stack = append(stack, v)
			case '}', ']':
				if v == '}' {
					depth--
				}
				if v == ']' && inParameters >= 0 && len(stack) > 0 && stack[len(stack)-1] == '[' {
					inParameters = -1
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		case string:
			if expectKey && len(stack) > 0 && stack[len(stack)-1] == '{' {
				key = v
				expectKey = false
				continue
			}
			if inParameters >= 0 && len(stack) > 0 && stack[len(stack)-1] == '[' {
				switch {
				case inParameters > bestDepth:
					bestDepth, best = inParameters, []string{v}
				case inParameters == bestDepth:
					best = append(best, v)
				}
			}
		}
		// After a value inside an object, the next string is a key.
		if len(stack) > 0 && stack[len(stack)-1] == '{' {
			expectKey = true
		}
	}
}

// deepestParameters returns the parameters of the deepest nodes that have some, and their depth.
func deepestParameters(node runtimeMessage, depth int) (int, []string) {
	bestDepth, best := -1, []string(nil)
	if len(node.Parameters) > 0 {
		bestDepth, best = depth, node.Parameters
	}
	for _, child := range node.Children {
		d, params := deepestParameters(child, depth+1)
		switch {
		case d > bestDepth:
			bestDepth, best = d, params
		case d == bestDepth && d >= 0:
			best = append(append([]string{}, best...), params...)
		}
	}
	return bestDepth, best
}

// getAll reads an OData v2 collection: it requires 200, decodes d.results and
// follows d.__next until it is absent. A relative __next is resolved against
// the URL of the page that returned it. On an unexpected status, the status is
// returned with the error.
func (c *BTPClient) getAll(collectionURL string) ([]json.RawMessage, int, error) {
	var all []json.RawMessage
	visited := map[string]bool{}
	next := collectionURL
	for next != "" {
		if visited[next] {
			return nil, 0, fmt.Errorf("pagination loops on %s", next)
		}
		visited[next] = true
		status, body, err := c.send(false, http.MethodGet, next, nil)
		if err != nil {
			return nil, 0, err
		}
		if status != http.StatusOK {
			return nil, status, unexpectedStatus(status, body)
		}
		var page struct {
			D struct {
				Results []json.RawMessage `json:"results"`
				Next    string            `json:"__next"`
			} `json:"d"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, status, fmt.Errorf("reading %s: %w", next, err)
		}
		all = append(all, page.D.Results...)
		if page.D.Next == "" {
			break
		}
		base, err := url.Parse(next)
		if err != nil {
			return nil, status, err
		}
		ref, err := url.Parse(page.D.Next)
		if err != nil {
			return nil, status, fmt.Errorf("reading next page link %q: %w", page.D.Next, err)
		}
		next = base.ResolveReference(ref).String()
	}
	return all, http.StatusOK, nil
}

const (
	packagesURL         = "%s/api/v1/IntegrationPackages"
	packageArtifactsURL = "%s/api/v1/IntegrationPackages('%s')/%s"
)

var (
	ErrPackageNotFound     = errors.New("package not found")
	ErrUnknownArtifactType = errors.New("unknown artifact type")
)

// ArtifactType is a kind of designtime artifact that a package holds.
type ArtifactType string

const (
	ArtifactTypeIflow            ArtifactType = "iflow"
	ArtifactTypeValueMapping     ArtifactType = "value-mapping"
	ArtifactTypeMessageMapping   ArtifactType = "message-mapping"
	ArtifactTypeScriptCollection ArtifactType = "script-collection"
)

// artifactTypes is the single list of supported types, in sort order, with
// the OData collection that lists them under a package.
var artifactTypes = []struct {
	kind       ArtifactType
	collection string
}{
	{ArtifactTypeIflow, "IntegrationDesigntimeArtifacts"},
	{ArtifactTypeValueMapping, "ValueMappingDesigntimeArtifacts"},
	{ArtifactTypeMessageMapping, "MessageMappingDesigntimeArtifacts"},
	{ArtifactTypeScriptCollection, "ScriptCollectionDesigntimeArtifacts"},
}

// ArtifactTypes returns the supported artifact types, in sort order.
func ArtifactTypes() []ArtifactType {
	kinds := make([]ArtifactType, 0, len(artifactTypes))
	for _, t := range artifactTypes {
		kinds = append(kinds, t.kind)
	}
	return kinds
}

// rank is the position of the type in the sort order, -1 when unsupported.
func (t ArtifactType) rank() int {
	for i, known := range artifactTypes {
		if known.kind == t {
			return i
		}
	}
	return -1
}

// Package is an integration package of the tenant. Modified is zero when the
// tenant gives no date.
type Package struct {
	ID       string
	Name     string
	Version  string
	Modified time.Time
}

// PackageArtifact is a designtime artifact held by a package.
type PackageArtifact struct {
	PackageID string
	Type      ArtifactType
	ID        string
	Name      string
	Version   string
}

// ListPackages returns every integration package of the tenant.
func (c *BTPClient) ListPackages() ([]Package, error) {
	results, _, err := c.getAll(fmt.Sprintf(packagesURL, c.apiURL))
	if err != nil {
		return nil, fmt.Errorf("listing packages: %w", err)
	}
	packages := make([]Package, 0, len(results))
	for _, raw := range results {
		var item struct {
			ID           string          `json:"Id"`
			Name         string          `json:"Name"`
			Version      string          `json:"Version"`
			ModifiedDate json.RawMessage `json:"ModifiedDate"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("reading packages: %w", err)
		}
		modified, err := parseODataDate(item.ModifiedDate)
		if err != nil {
			return nil, fmt.Errorf("reading modification date of package %s: %w", item.ID, err)
		}
		packages = append(packages, Package{ID: item.ID, Name: item.Name, Version: item.Version, Modified: modified})
	}
	return packages, nil
}

// ListPackageArtifacts returns the artifacts of type kind held by packageID.
// An unknown package returns an error wrapping ErrPackageNotFound.
func (c *BTPClient) ListPackageArtifacts(packageID string, kind ArtifactType) ([]PackageArtifact, error) {
	rank := kind.rank()
	if rank < 0 {
		return nil, fmt.Errorf("%w: %q", ErrUnknownArtifactType, kind)
	}
	key := url.PathEscape(strings.ReplaceAll(packageID, "'", "''"))
	results, status, err := c.getAll(fmt.Sprintf(packageArtifactsURL, c.apiURL, key, artifactTypes[rank].collection))
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	if err != nil {
		return nil, err
	}
	artifacts := make([]PackageArtifact, 0, len(results))
	for _, raw := range results {
		var item struct {
			ID      string `json:"Id"`
			Name    string `json:"Name"`
			Version string `json:"Version"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		artifacts = append(artifacts, PackageArtifact{PackageID: packageID, Type: kind, ID: item.ID, Name: item.Name, Version: item.Version})
	}
	return artifacts, nil
}

// parseODataDate reads an OData v2 date: epoch milliseconds as a number or a
// string, /Date(ms)/ with an optional offset, or RFC 3339. Null and empty
// values are the zero time. The result is in UTC.
func parseODataDate(raw json.RawMessage) (time.Time, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return time.Time{}, nil
	}
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(raw, &text); err != nil {
			return time.Time{}, err
		}
	}
	if text == "" {
		return time.Time{}, nil
	}
	millis := text
	if strings.HasPrefix(text, "/Date(") && strings.HasSuffix(text, ")/") {
		millis = strings.TrimSuffix(strings.TrimPrefix(text, "/Date("), ")/")
		// An offset (+0000) may follow the milliseconds, which are already UTC.
		// The search starts after the first character to keep a leading minus.
		if len(millis) > 1 {
			if i := strings.IndexAny(millis[1:], "+-"); i >= 0 {
				millis = millis[:i+1]
			}
		}
	}
	if ms, err := strconv.ParseInt(millis, 10, 64); err == nil {
		return time.UnixMilli(ms).UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("unreadable date %q", text)
}

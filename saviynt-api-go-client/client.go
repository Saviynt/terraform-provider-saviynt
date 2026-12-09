// Copyright (c) 2025 Saviynt Inc.
// SPDX-License-Identifier: MPL-2.0

package saviyntapigoclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/saviynt/saviynt-api-go-client/connections"
	"github.com/saviynt/saviynt-api-go-client/dataset"
	"github.com/saviynt/saviynt-api-go-client/delegatedadministration"
	"github.com/saviynt/saviynt-api-go-client/dynamicattributes"
	"github.com/saviynt/saviynt-api-go-client/email"
	"github.com/saviynt/saviynt-api-go-client/endpoints"
	"github.com/saviynt/saviynt-api-go-client/entitlements"
	"github.com/saviynt/saviynt-api-go-client/entitlementtype"
	"github.com/saviynt/saviynt-api-go-client/filedirectory"
	"github.com/saviynt/saviynt-api-go-client/job_control"
	"github.com/saviynt/saviynt-api-go-client/mtlsauthentication"
	"github.com/saviynt/saviynt-api-go-client/privileges"
	"github.com/saviynt/saviynt-api-go-client/roles"
	"github.com/saviynt/saviynt-api-go-client/savroles"
	"github.com/saviynt/saviynt-api-go-client/securitysystems"
	"github.com/saviynt/saviynt-api-go-client/tasks"
	"github.com/saviynt/saviynt-api-go-client/transports"
	"github.com/saviynt/saviynt-api-go-client/users"
	"github.com/saviynt/saviynt-api-go-client/utility"
	"golang.org/x/oauth2"
)

const (
	apiLoginPath         = "/ECM/api/login"
	oauth2TokenPath      = "/ECM/oauth2/token"
	headerAuthorization  = "Authorization"
	tokenTypeBasic       = "Basic"
	paramOAuth2ExpiresIn = "expires_in"
)

type Client struct {
	serverURL                     string
	Username                      *string
	token                         *oauth2.Token
	httpClient                    *http.Client
	Utility                       *utility.UtilityAPIService
	utilityClient                 *utility.APIClient
	Connections                   *connections.ConnectionsAPIService
	connectionsClient             *connections.APIClient
	Dataset                       *dataset.DatasetAPIService
	datasetClient                 *dataset.APIClient
	Roles                         *roles.RolesAPIService
	rolesClient                   *roles.APIClient
	DelegatedAdministration       *delegatedadministration.DelegatedAdministrationAPIService
	delegatedAdministrationClient *delegatedadministration.APIClient
	DynamicAttributes             *dynamicattributes.DynamicAttributesAPIService
	dynamicAttributesClient       *dynamicattributes.APIClient
	Email                         *email.EmailAPIService
	emailClient                   *email.APIClient
	Endpoints                     *endpoints.EndpointsAPIService
	endpointsClient               *endpoints.APIClient
	Entitlements                  *entitlements.EntitlementAPIService
	entitlementsClient            *entitlements.APIClient
	EntitlementType               *entitlementtype.EntitlementTypeAPIService
	entitlementTypeClient         *entitlementtype.APIClient
	FileDirectory                 *filedirectory.FileDirectoryAPIService
	fileDirectoryClient           *filedirectory.APIClient
	JobControl                    *job_control.JobControlAPIService
	jobControlClient              *job_control.APIClient
	MTLSAuthentication            *mtlsauthentication.MTLSAuthenticationAPIService
	mtlsAuthenticationClient      *mtlsauthentication.APIClient
	Privileges                    *privileges.PrivilegeAPIService
	privilegesClient              *privileges.APIClient
	SAVRoles                      *savroles.SAVRolesAPIService
	savRolesClient                *savroles.APIClient
	SecuritySystems               *securitysystems.SecuritySystemsAPIService
	securitySystemsClient         *securitysystems.APIClient
	Tasks                         *tasks.TasksAPIService
	tasksClient                   *tasks.APIClient
	Transports                    *transports.TransportsAPIService
	transportsClient              *transports.APIClient
	Users                         *users.UsersAPIService
	usersClient                   *users.APIClient
}

func newClientHTTPClient(serverURL string, username *string, httpClient *http.Client) *Client {
	c := &Client{
		serverURL:  serverURL,
		httpClient: httpClient}
	if username != nil {
		c.Username = Pointer(*username)
	}
	c.utilityClient = newClientUtility(c.APIBaseURL(), c.httpClient)
	c.Utility = c.utilityClient.UtilityAPI
	c.connectionsClient = newClientConnections(c.APIBaseURL(), c.httpClient)
	c.Connections = c.connectionsClient.ConnectionsAPI
	c.datasetClient = newClientDataset(c.APIBaseURL(), c.httpClient)
	c.Dataset = c.datasetClient.DatasetAPI
	c.rolesClient = newClientRoles(c.APIBaseURL(), c.httpClient)
	c.Roles = c.rolesClient.RolesAPI
	c.delegatedAdministrationClient = newClientDelegatedAdministration(c.APIBaseURL(), c.httpClient)
	c.DelegatedAdministration = c.delegatedAdministrationClient.DelegatedAdministrationAPI
	c.dynamicAttributesClient = newClientDynamicAttributes(c.APIBaseURL(), c.httpClient)
	c.DynamicAttributes = c.dynamicAttributesClient.DynamicAttributesAPI
	c.emailClient = newClientEmail(c.APIBaseURL(), c.httpClient)
	c.Email = c.emailClient.EmailAPI
	c.endpointsClient = newClientEndpoints(c.APIBaseURL(), c.httpClient)
	c.Endpoints = c.endpointsClient.EndpointsAPI
	c.entitlementsClient = newClientEntitlements(c.APIBaseURL(), c.httpClient)
	c.Entitlements = c.entitlementsClient.EntitlementAPI
	c.entitlementTypeClient = newClientEntitlementType(c.APIBaseURL(), c.httpClient)
	c.EntitlementType = c.entitlementTypeClient.EntitlementTypeAPI
	c.fileDirectoryClient = newClientFileDirectory(c.APIBaseURL(), c.httpClient)
	c.FileDirectory = c.fileDirectoryClient.FileDirectoryAPI
	c.jobControlClient = newClientJobControl(c.APIBaseURL(), c.httpClient)
	c.JobControl = c.jobControlClient.JobControlAPI
	c.mtlsAuthenticationClient = newClientMTLSAuthentication(c.APIBaseURL(), c.httpClient)
	c.MTLSAuthentication = c.mtlsAuthenticationClient.MTLSAuthenticationAPI
	c.privilegesClient = newClientPrivileges(c.APIBaseURL(), c.httpClient)
	c.Privileges = c.privilegesClient.PrivilegeAPI
	c.savRolesClient = newClientSAVRoles(c.APIBaseURL(), c.httpClient)
	c.SAVRoles = c.savRolesClient.SAVRolesAPI
	c.securitySystemsClient = newClientSecuritySystems(c.APIBaseURL(), c.httpClient)
	c.SecuritySystems = c.securitySystemsClient.SecuritySystemsAPI
	c.tasksClient = newClientTasks(c.APIBaseURL(), c.httpClient)
	c.Tasks = c.tasksClient.TasksAPI
	c.transportsClient = newClientTransports(c.APIBaseURL(), c.httpClient)
	c.Transports = c.transportsClient.TransportsAPI
	c.usersClient = newClientUsers(c.APIBaseURL(), c.httpClient)
	c.Users = c.usersClient.UsersAPI
	return c
}

type Credentials struct {
	ServerURL string `json:"serverURL"`
	Username  string `json:"username"`
	Password  string `json:"password"`
}

func NewClient(ctx context.Context, creds Credentials) (*Client, error) {
	if tok, err := newOAuth2TokenBasicAuth(loginURL(creds.ServerURL), creds.Username, creds.Password); err != nil {
		return nil, err
	} else {
		c := NewClientToken(ctx, creds.ServerURL, Pointer(creds.Username), tok)
		c.token = tok
		return c, nil
	}
}

func NewClientPasswordEnv(ctx context.Context, envvar string) (*Client, Credentials, error) {
	v := os.Getenv(envvar)
	if v == "" {
		return nil, Credentials{}, errors.New("env var cannot be empty")
	} else if strings.Index(strings.TrimSpace(v), "{") != 0 {
		return nil, Credentials{}, errors.New("env var must be a json object")
	}
	creds := Credentials{}
	if err := json.Unmarshal([]byte(v), &creds); err != nil {
		return nil, creds, err
	}
	clt, err := NewClient(ctx, creds)
	return clt, creds, err
}

func NewClientToken(ctx context.Context, serverURL string, username *string, token *oauth2.Token) *Client {
	c := newClientHTTPClient(serverURL, username, newClientToken(ctx, token))
	c.token = token
	return c
}

// NewClientTokenExchange creates a client via OAuth2 Token Exchange (RFC 8693).
// subjectToken is typically an Entra ID access token; scope is the Saviynt ExternalConnection name.
// subjectTokenType defaults to urn:ietf:params:oauth:token-type:access_token if empty.
// grantType defaults to urn:ietf:params:oauth:grant-type:token-exchange if empty.
func NewClientTokenExchange(ctx context.Context, serverURL, subjectToken, subjectTokenType, grantType, scope string) (*Client, error) {
	if subjectTokenType == "" {
		subjectTokenType = "urn:ietf:params:oauth:token-type:access_token"
	}
	if grantType == "" {
		grantType = "urn:ietf:params:oauth:grant-type:token-exchange"
	}
	tok, err := newOAuth2TokenExchange(ctx, tokenExchangeURL(serverURL), subjectToken, subjectTokenType, grantType, scope)
	if err != nil {
		return nil, err
	}
	var username *string
	if u, ok := tok.Extra("username").(string); ok && u != "" {
		username = Pointer(u)
	}
	return NewClientToken(ctx, serverURL, username, tok), nil
}

// NewClientAccessToken creates a client from an existing Saviynt Bearer access token.
// No re-authentication is performed; the token is used as-is.
// Pass a non-empty refreshToken to enable automatic token refresh when the access token expires.
func NewClientAccessToken(ctx context.Context, serverURL, accessToken, refreshToken string) *Client {
	tok := &oauth2.Token{AccessToken: accessToken, RefreshToken: refreshToken}
	return NewClientToken(ctx, serverURL, nil, tok)
}

func (c *Client) APIBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(c.serverURL), "/")
}

func (c *Client) Token() *oauth2.Token {
	return c.token
}

func newClientUtility(apiBaseURL string, httpClient *http.Client) *utility.APIClient {
	cfg := utility.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = utility.ServerConfigurations{{URL: apiBaseURL}}
	return utility.NewAPIClient(cfg)
}

func newClientConnections(apiBaseURL string, httpClient *http.Client) *connections.APIClient {
	cfg := connections.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = connections.ServerConfigurations{{URL: apiBaseURL}}
	return connections.NewAPIClient(cfg)
}

func newClientRoles(apiBaseURL string, httpClient *http.Client) *roles.APIClient {
	cfg := roles.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = roles.ServerConfigurations{{URL: apiBaseURL}}
	return roles.NewAPIClient(cfg)
}

func newClientDelegatedAdministration(apiBaseURL string, httpClient *http.Client) *delegatedadministration.APIClient {
	cfg := delegatedadministration.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = delegatedadministration.ServerConfigurations{{URL: apiBaseURL}}
	return delegatedadministration.NewAPIClient(cfg)
}

func newClientDynamicAttributes(apiBaseURL string, httpClient *http.Client) *dynamicattributes.APIClient {
	cfg := dynamicattributes.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = dynamicattributes.ServerConfigurations{{URL: apiBaseURL}}
	return dynamicattributes.NewAPIClient(cfg)
}

func newClientEmail(apiBaseURL string, httpClient *http.Client) *email.APIClient {
	cfg := email.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = email.ServerConfigurations{{URL: apiBaseURL}}
	return email.NewAPIClient(cfg)
}

func newClientEndpoints(apiBaseURL string, httpClient *http.Client) *endpoints.APIClient {
	cfg := endpoints.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = endpoints.ServerConfigurations{{URL: apiBaseURL}}
	return endpoints.NewAPIClient(cfg)
}

func newClientEntitlements(apiBaseURL string, httpClient *http.Client) *entitlements.APIClient {
	cfg := entitlements.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = entitlements.ServerConfigurations{{URL: apiBaseURL}}
	return entitlements.NewAPIClient(cfg)
}

func newClientEntitlementType(apiBaseURL string, httpClient *http.Client) *entitlementtype.APIClient {
	cfg := entitlementtype.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = entitlementtype.ServerConfigurations{{URL: apiBaseURL}}
	return entitlementtype.NewAPIClient(cfg)
}

func newClientDataset(apiBaseURL string, httpClient *http.Client) *dataset.APIClient {
	cfg := dataset.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = dataset.ServerConfigurations{{URL: apiBaseURL}}
	return dataset.NewAPIClient(cfg)
}

func newClientFileDirectory(apiBaseURL string, httpClient *http.Client) *filedirectory.APIClient {
	cfg := filedirectory.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = filedirectory.ServerConfigurations{{URL: apiBaseURL}}
	return filedirectory.NewAPIClient(cfg)
}

func newClientJobControl(apiBaseURL string, httpClient *http.Client) *job_control.APIClient {
	cfg := job_control.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = job_control.ServerConfigurations{{URL: apiBaseURL}}
	return job_control.NewAPIClient(cfg)
}

func newClientMTLSAuthentication(apiBaseURL string, httpClient *http.Client) *mtlsauthentication.APIClient {
	cfg := mtlsauthentication.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = mtlsauthentication.ServerConfigurations{{URL: apiBaseURL}}
	return mtlsauthentication.NewAPIClient(cfg)
}

func newClientPrivileges(apiBaseURL string, httpClient *http.Client) *privileges.APIClient {
	cfg := privileges.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = privileges.ServerConfigurations{{URL: apiBaseURL}}
	return privileges.NewAPIClient(cfg)
}

func newClientSAVRoles(apiBaseURL string, httpClient *http.Client) *savroles.APIClient {
	cfg := savroles.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = savroles.ServerConfigurations{{URL: apiBaseURL}}
	return savroles.NewAPIClient(cfg)
}

func newClientSecuritySystems(apiBaseURL string, httpClient *http.Client) *securitysystems.APIClient {
	cfg := securitysystems.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = securitysystems.ServerConfigurations{{URL: apiBaseURL}}
	return securitysystems.NewAPIClient(cfg)
}

func newClientTasks(apiBaseURL string, httpClient *http.Client) *tasks.APIClient {
	cfg := tasks.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = tasks.ServerConfigurations{{URL: apiBaseURL}}
	return tasks.NewAPIClient(cfg)
}

func newClientTransports(apiBaseURL string, httpClient *http.Client) *transports.APIClient {
	cfg := transports.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = transports.ServerConfigurations{{URL: apiBaseURL}}
	return transports.NewAPIClient(cfg)
}

func newClientUsers(apiBaseURL string, httpClient *http.Client) *users.APIClient {
	cfg := users.NewConfiguration()
	cfg.HTTPClient = httpClient
	cfg.Servers = users.ServerConfigurations{{URL: apiBaseURL}}
	return users.NewAPIClient(cfg)
}

func newOAuth2TokenBasicAuth(tokenURL, username, password string) (*oauth2.Token, error) {
	client := &http.Client{}
	req, err := http.NewRequest(http.MethodPost, tokenURL, nil)
	if err != nil {
		return nil, err
	}
	header := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	req.Header.Add(headerAuthorization, tokenTypeBasic+" "+header)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	} else if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("saviynt token response status (%s)", strconv.Itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	} else if len(b) == 0 {
		return nil, errors.New("saviynt token body is empty")
	}
	return parseToken(b)
}

func loginURL(serverURL string) string {
	return strings.TrimSuffix(strings.TrimSpace(serverURL), "/") + apiLoginPath
}

func tokenExchangeURL(serverURL string) string {
	return strings.TrimSuffix(strings.TrimSpace(serverURL), "/") + oauth2TokenPath
}

func newOAuth2TokenExchange(ctx context.Context, tokenURL, subjectToken, subjectTokenType, grantType, scope string) (*oauth2.Token, error) {
	form := url.Values{}
	form.Set("grant_type", grantType)
	form.Set("subject_token", subjectToken)
	form.Set("subject_token_type", subjectTokenType)
	form.Set("scope", scope)

	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("saviynt token exchange response status (%d): %s", resp.StatusCode, string(body))
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	} else if len(b) == 0 {
		return nil, errors.New("saviynt token exchange response body is empty")
	}
	return parseToken(b)
}

func parseToken(rawToken []byte) (*oauth2.Token, error) {
	tok := &oauth2.Token{}
	err := json.Unmarshal(rawToken, tok)
	if err != nil {
		return tok, wrapError(err, fmt.Sprintf("parse OAuth 2.0 token: (%s)", string(rawToken)))
	}
	msi := map[string]any{}
	err = json.Unmarshal(rawToken, &msi)
	if err != nil {
		return tok, wrapError(err, "parse OAuth 2.0 token as msi")
	}
	tok = tok.WithExtra(msi)
	// convert `expires_in` to `Expiry` with 1 minute leeway.
	if tok.Expiry.IsZero() {
		expiresIn := tok.Extra(paramOAuth2ExpiresIn)
		if expiresIn != nil {
			if expiresInFloat, ok := expiresIn.(float64); ok {
				if expiresInFloat > 60 { // subtract 1 minute for defensive handling
					expiresInFloat -= 60
				}
				if expiresInFloat > 0 {
					tok.Expiry = time.Now().UTC().Add(time.Duration(expiresInFloat) * time.Second)
				}
			}
		}
	}
	return tok, nil
}

func newClientToken(ctx context.Context, tok *oauth2.Token) *http.Client {
	oAuthConfig := &oauth2.Config{}
	return oAuthConfig.Client(ctx, tok)
}

func Pointer[E any](e E) *E { return &e }

func wrapError(err error, wrapPrefix string) error {
	if err == nil || wrapPrefix == "" {
		return err
	}
	return fmt.Errorf("%s: [%w]", wrapPrefix, err)
}

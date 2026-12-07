// Package salesforce is a Salesforce REST API client for Laravel for Go: SOQL queries, SOSL
// search and sObject CRUD. It signs in with the OAuth username-password flow and caches the
// session (token + instance URL) for two hours, signing in again once when the API answers 401.
package salesforce

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
)

// SessionCacheKey is where the session is cached.
const SessionCacheKey = "salesforce.access_token"

// Config is the client config, read from SALESFORCE_* env vars.
type Config struct {
	// LoginURL (SALESFORCE_LOGIN_URL), default https://login.salesforce.com
	// (https://test.salesforce.com for sandboxes).
	LoginURL string
	// ClientID (SALESFORCE_CLIENT_ID) is the connected app consumer key.
	ClientID string
	// ClientSecret (SALESFORCE_CLIENT_SECRET) is the connected app consumer secret.
	ClientSecret string
	// Username (SALESFORCE_USERNAME).
	Username string
	// Password (SALESFORCE_PASSWORD).
	Password string
	// SecurityToken (SALESFORCE_SECURITY_TOKEN) is appended to the password.
	SecurityToken string
	// APIVersion (SALESFORCE_API_VERSION), default v59.0.
	APIVersion string
}

// DefaultConfig is the config without env vars.
func DefaultConfig() Config {
	return Config{LoginURL: "https://login.salesforce.com", APIVersion: "v59.0"}
}

// APIError is a call or sign-in Salesforce refused: the first error's message (or
// error_description / error), the HTTP status and the whole body.
type APIError struct {
	Status  int
	Message string
	Body    any
}

func (e *APIError) Error() string { return e.Message }

func apiError(status int, body any) *APIError {
	message := fmt.Sprintf("Salesforce API error (HTTP %d).", status)
	if list, ok := body.([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if m, ok := first["message"].(string); ok {
				message = m
			}
		}
	} else if m, ok := body.(map[string]any); ok {
		if s, ok := m["error_description"].(string); ok {
			message = s
		} else if s, ok := m["error"].(string); ok {
			message = s
		}
	}
	return &APIError{Status: status, Message: message, Body: body}
}

// Client is the package and the client.
type Client struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Client {
	c := &Client{configure: configure, config: DefaultConfig()}
	for _, f := range configure {
		f(&c.config)
	}
	return c
}

// WithConfig returns a client for cfg, without the package's env reading.
func WithConfig(cfg Config) *Client { return &Client{config: cfg} }

// Register reads SALESFORCE_* and installs the client.
func (c *Client) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	if v := env.String("SALESFORCE_LOGIN_URL", ""); v != "" {
		cfg.LoginURL = v
	}
	cfg.ClientID = env.String("SALESFORCE_CLIENT_ID", "")
	cfg.ClientSecret = env.String("SALESFORCE_CLIENT_SECRET", "")
	cfg.Username = env.String("SALESFORCE_USERNAME", "")
	cfg.Password = env.String("SALESFORCE_PASSWORD", "")
	cfg.SecurityToken = env.String("SALESFORCE_SECURITY_TOKEN", "")
	if v := env.String("SALESFORCE_API_VERSION", ""); v != "" {
		cfg.APIVersion = v
	}
	for _, f := range c.configure {
		f(&cfg)
	}
	c.config = cfg
	app.Services(c)
	return nil
}

// From resolves the registered client.
func From(ctx context.Context) *Client { return laravel.ServicesOf[*Client](ctx) }

type session struct {
	AccessToken string `json:"access_token"`
	InstanceURL string `json:"instance_url"`
}

// session returns the cached session or signs in.
func (c *Client) session(ctx context.Context) (session, error) {
	if s, ok, err := cache.Get[session](ctx, SessionCacheKey); err != nil || ok && s.AccessToken != "" && s.InstanceURL != "" {
		return s, err
	}
	res, err := httpclient.AcceptJSON().Form(url.Values{
		"grant_type":    {"password"},
		"client_id":     {c.config.ClientID},
		"client_secret": {c.config.ClientSecret},
		"username":      {c.config.Username},
		"password":      {c.config.Password + c.config.SecurityToken},
	}).Post(ctx, strings.TrimRight(c.config.LoginURL, "/")+"/services/oauth2/token")
	if err != nil {
		return session{}, err
	}
	if res.Failed() {
		body, _ := res.JSON[any]()
		return session{}, apiError(res.Status, body)
	}
	s, _ := res.JSON[session]()
	return s, cache.Put(ctx, SessionCacheKey, s, 2*time.Hour)
}

// Request sends any call under /services/data/<version>; a non-nil body is sent as JSON.
// Answers without a body (204 on update/delete) come back as nil.
func (c *Client) Request(ctx context.Context, method, path string, query url.Values, body any) (any, error) {
	path = "/services/data/" + c.config.APIVersion + path
	for attempt := 0; ; attempt++ {
		s, err := c.session(ctx)
		if err != nil {
			return nil, err
		}
		req := httpclient.BaseURL(strings.TrimRight(s.InstanceURL, "/")).Token(s.AccessToken).AcceptJSON()
		if len(query) > 0 {
			req = req.Query(query)
		}
		if body != nil {
			req = req.JSON(body)
		}
		res, err := req.Send(ctx, method, path)
		if err != nil {
			return nil, err
		}
		if res.Status == http.StatusUnauthorized && attempt == 0 {
			if err := cache.Forget(ctx, SessionCacheKey); err != nil {
				return nil, err
			}
			continue
		}
		data, _ := res.JSON[any]()
		if res.Failed() {
			return nil, apiError(res.Status, data)
		}
		return data, nil
	}
}

func object(data any, err error) (map[string]any, error) {
	m, _ := data.(map[string]any)
	return m, err
}

// Query runs a SOQL query (SELECT Id, Name FROM Account LIMIT 10): totalSize, done, records.
func (c *Client) Query(ctx context.Context, soql string) (map[string]any, error) {
	return object(c.Request(ctx, http.MethodGet, "/query", url.Values{"q": {soql}}, nil))
}

// Search runs a SOSL search (FIND {Acme} IN NAME FIELDS RETURNING Account(Id, Name)).
func (c *Client) Search(ctx context.Context, sosl string) (map[string]any, error) {
	return object(c.Request(ctx, http.MethodGet, "/search", url.Values{"q": {sosl}}, nil))
}

// SObject is one sObject type (Account, Contact, Lead, My_Object__c, ...).
func (c *Client) SObject(name string) SObject { return SObject{client: c, name: name} }

// SObject is the records of one sObject type.
type SObject struct {
	client *Client
	name   string
}

// Find returns a record, with only fields when any are given.
func (o SObject) Find(ctx context.Context, id string, fields ...string) (map[string]any, error) {
	var query url.Values
	if len(fields) > 0 {
		query = url.Values{"fields": {strings.Join(fields, ",")}}
	}
	return object(o.client.Request(ctx, http.MethodGet, "/sobjects/"+o.name+"/"+id, query, nil))
}

// Create answers {"id": "...", "success": true, "errors": []}.
func (o SObject) Create(ctx context.Context, data map[string]any) (map[string]any, error) {
	return object(o.client.Request(ctx, http.MethodPost, "/sobjects/"+o.name, nil, data))
}

func (o SObject) Update(ctx context.Context, id string, data map[string]any) error {
	_, err := o.client.Request(ctx, http.MethodPatch, "/sobjects/"+o.name+"/"+id, nil, data)
	return err
}

func (o SObject) Delete(ctx context.Context, id string) error {
	_, err := o.client.Request(ctx, http.MethodDelete, "/sobjects/"+o.name+"/"+id, nil, nil)
	return err
}

// Describe returns the fields, relationships and metadata of the type.
func (o SObject) Describe(ctx context.Context) (map[string]any, error) {
	return object(o.client.Request(ctx, http.MethodGet, "/sobjects/"+o.name+"/describe", nil, nil))
}

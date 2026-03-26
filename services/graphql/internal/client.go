package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ServiceClient is a typed HTTP client for calling downstream microservices.
type ServiceClient struct {
	http    *http.Client
	baseURL map[string]string
}

// ServiceURLs holds the base URLs of all downstream services.
type ServiceURLs struct {
	User    string
	Product string
	Order   string
	Payment string
}

// NewServiceClient constructs a ServiceClient with a 10s timeout.
func NewServiceClient(urls ServiceURLs) *ServiceClient {
	return &ServiceClient{
		http: &http.Client{Timeout: 10 * time.Second},
		baseURL: map[string]string{
			"user":    urls.User,
			"product": urls.Product,
			"order":   urls.Order,
			"payment": urls.Payment,
		},
	}
}

// get performs a GET request against a service and decodes the JSON body into dst.
func (c *ServiceClient) get(ctx context.Context, service, path string, dst any) error {
	base, ok := c.baseURL[service]
	if !ok {
		return fmt.Errorf("graphql client: unknown service %q", service)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	// Forward Authorization header if present.
	if auth := ctx.Value(contextKeyAuth).(string); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("graphql client: %s GET %s: %w", service, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("graphql client: %s GET %s: status %d: %s", service, path, resp.StatusCode, body)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// post performs a POST request against a service.
func (c *ServiceClient) post(ctx context.Context, service, path string, body any, dst any) error {
	base, ok := c.baseURL[service]
	if !ok {
		return fmt.Errorf("graphql client: unknown service %q", service)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if auth, _ := ctx.Value(contextKeyAuth).(string); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("graphql client: %s POST %s: %w", service, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		rb, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("graphql client: %s POST %s: status %d: %s", service, path, resp.StatusCode, rb)
	}
	if dst != nil {
		return json.NewDecoder(resp.Body).Decode(dst)
	}
	return nil
}

// ---- Context key for auth token -------------------------------------------

type ctxKey string

const contextKeyAuth ctxKey = "authorization"

// WithAuth attaches an authorization header value to a context.
func WithAuth(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, contextKeyAuth, token)
}

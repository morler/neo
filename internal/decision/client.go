package decision

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	requestTimeout = 10 * time.Second
	maxBodyBytes   = 1 << 20
)

// Input sends a shared state once for every named question in a batch.
type Input struct {
	State     json.RawMessage `json:"state"`
	Questions []Question      `json:"questions"`
}

// Client sends one bounded request per call. It neither retries nor follows
// redirects: a repeated decision can cost money, and the request contains data.
type Client struct {
	provider string
	backend
	http *http.Client
}

func NewClient(cfg Config) *Client {
	b := backendFor(cfg.Provider)
	if cfg.Endpoint != "" {
		b.endpoint = cfg.Endpoint
	}
	if cfg.Model != "" {
		b.model = cfg.Model
	}
	return &Client{provider: cfg.Provider, backend: b, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) Ask(ctx context.Context, input Input) (map[string]Answer, error) {
	expected, err := validateInput(input)
	if err != nil {
		return nil, err
	}
	if c.keyEnv == "" {
		return nil, errors.New("no decision model provider configured")
	}
	body, err := c.encode(input, expected)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(os.Getenv(c.keyEnv))
	if key == "" {
		return nil, fmt.Errorf("decision model %s: set %s", c.provider, c.keyEnv)
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("decision model request exceeds %d bytes", maxBodyBytes)
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	response, err := c.send(ctx, key, body)
	if err != nil {
		return nil, err
	}
	answers, err := c.decode(response)
	if err != nil {
		return nil, fmt.Errorf("decision model %s: %w", c.provider, err)
	}
	return validateAnswers(answers, expected, key)
}

func (c *Client) send(ctx context.Context, key string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("decision model %s: invalid endpoint", c.provider)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if c.provider == "openrouter" {
		req.Header.Set("X-Title", "Neo")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.requestError(ctx, "request failed")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("decision model %s: HTTP %d; check %s and model access", c.provider, resp.StatusCode, c.keyEnv)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("decision model %s: HTTP 429; rate limit exceeded", c.provider)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, fmt.Errorf("decision model %s: HTTP %d", c.provider, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, c.requestError(ctx, "could not read response")
	}
	if len(data) > maxBodyBytes {
		return nil, fmt.Errorf("decision model %s: response exceeds %d bytes", c.provider, maxBodyBytes)
	}
	return data, nil
}

func (c *Client) requestError(ctx context.Context, problem string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("decision model %s: %w", c.provider, err)
	}
	// Transport errors can contain the endpoint URL. Upstream error bodies can
	// contain the request payload or credentials. Neither belongs in a tool result.
	return fmt.Errorf("decision model %s: %s", c.provider, problem)
}

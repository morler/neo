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

// Question is a named choice among caller-supplied options.
type Question struct {
	Name         string   `json:"name"`
	Instructions string   `json:"instructions"`
	Choices      []Choice `json:"choices"`
}

type Choice struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}

type Answer struct {
	Choice     string  `json:"choice"`
	Confidence float64 `json:"confidence"`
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
	key := strings.TrimSpace(os.Getenv(c.keyEnv))
	if key == "" {
		return nil, fmt.Errorf("decision model %s: set %s", c.provider, c.keyEnv)
	}
	body, err := c.encode(input)
	if err != nil {
		return nil, err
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

func validateInput(in Input) (map[string]map[string]bool, error) {
	state := bytes.TrimSpace(in.State)
	if len(state) == 0 || (state[0] != '"' && state[0] != '{') || !json.Valid(state) {
		return nil, errors.New("state must be text or a JSON object")
	}
	if len(in.Questions) == 0 {
		return nil, errors.New("at least one question is required")
	}
	expected := make(map[string]map[string]bool, len(in.Questions))
	for i, q := range in.Questions {
		if strings.TrimSpace(q.Name) == "" || strings.TrimSpace(q.Instructions) == "" {
			return nil, fmt.Errorf("questions[%d] needs a name and instructions", i)
		}
		if _, exists := expected[q.Name]; exists {
			return nil, fmt.Errorf("questions[%d] has a duplicate name", i)
		}
		if len(q.Choices) < 2 {
			return nil, fmt.Errorf("questions[%d] needs at least two choices", i)
		}
		choices := make(map[string]bool, len(q.Choices))
		for j, choice := range q.Choices {
			if strings.TrimSpace(choice.Value) == "" || strings.TrimSpace(choice.Description) == "" || choices[choice.Value] {
				return nil, fmt.Errorf("questions[%d].choices[%d] needs a unique value and a description", i, j)
			}
			choices[choice.Value] = true
		}
		expected[q.Name] = choices
	}
	return expected, nil
}

func validateAnswers(wire map[string]wireAnswer, expected map[string]map[string]bool, key string) (map[string]Answer, error) {
	out := make(map[string]Answer, len(expected))
	for name, a := range wire {
		choices, ok := expected[name]
		if !ok {
			return nil, errors.New("decision response has an unexpected answer name")
		}
		if a.Type == "refusal" {
			return nil, errors.New("decision model refused a question")
		}
		if a.Type != "choice" || !choices[a.Choice] {
			return nil, errors.New("decision response has an invalid choice")
		}
		if a.Confidence == nil || *a.Confidence < 0 || *a.Confidence > 1 {
			return nil, errors.New("decision response is missing a confidence between 0 and 1")
		}
		// Check decoded output, including credentials escaped by a gateway.
		if strings.Contains(name, key) || strings.Contains(a.Choice, key) {
			return nil, errors.New("decision answer contains the API key")
		}
		out[name] = Answer{Choice: a.Choice, Confidence: *a.Confidence}
	}
	if len(out) != len(expected) {
		return nil, errors.New("decision response is missing one or more answers")
	}
	return out, nil
}

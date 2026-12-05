// Package custom builds provider clients from a user-declared backend under
// `providers:` in neo.yaml. Every such backend speaks the OpenAI Chat
// Completions shape, so the package is a thin constructor over
// internal/llm/chatcompletions rather than a new adapter.
package custom

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/chatcompletions"
	"github.com/owainlewis/neo/internal/llm/retry"
)

// Spec is the subset of a custom provider's configuration the client needs. It
// is defined here so the llm layer does not import internal/config.
type Spec struct {
	// Name is the provider name used in neo.yaml and in error messages.
	Name string
	// Endpoint is the chat-completions URL. A base URL such as https://host/v1
	// is completed with the chat-completions path, matching how config
	// normalizes providers.<name>.endpoint.
	Endpoint string
	// APIKeyEnv names the environment variable holding the API key. Empty
	// means the endpoint is unauthenticated and no Authorization header is
	// sent.
	APIKeyEnv string
	// PromptCacheKey enables the optional OpenAI prompt cache routing hint.
	PromptCacheKey bool
	// DefaultModel is used when the session supplies no model.
	DefaultModel string
	// Headers are extra request headers the backend requires, applied to both
	// the chat request and the catalogue fetch. A value may contain the
	// {session_id} placeholder, which is replaced with the client's stable id.
	// Some gateways demand one: OpenCode Go answers 400 MissingSessionID when
	// x-opencode-session is absent.
	Headers map[string]string
}

// New builds a chat-completions client for spec. A configured but unset or
// empty API key environment variable fails immediately, so a missing credential
// surfaces at startup instead of as a 401 mid-conversation.
func New(spec Spec) (*chatcompletions.Client, error) {
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return nil, fmt.Errorf("custom provider: name is required")
	}
	endpoint := strings.TrimSpace(spec.Endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("custom provider %s: endpoint is required", name)
	}
	endpoint = chatCompletionsEndpoint(endpoint)

	key, err := apiKey(spec.APIKeyEnv, name)
	if err != nil {
		return nil, err
	}
	return &chatcompletions.Client{
		ProviderName:       name,
		APIKey:             key,
		Endpoint:           endpoint,
		DefaultModel:       strings.TrimSpace(spec.DefaultModel),
		SendPromptCacheKey: spec.PromptCacheKey,
		Headers:            expandHeaders(spec.Headers),
		HTTP:               retry.NewHTTPClient(),
		MaxRetries:         4,
		BaseDelay:          500 * time.Millisecond,
		CredentialHint:     credentialHint(spec.APIKeyEnv, name),
	}, nil
}

// apiKey reads the configured environment variable. An empty variable name is
// not an error: local runtimes commonly need no key at all.
func apiKey(env, name string) (string, error) {
	env = strings.TrimSpace(env)
	if env == "" {
		return "", nil
	}
	key := strings.TrimSpace(os.Getenv(env))
	if key == "" {
		return "", fmt.Errorf(
			"%s is not set. Export the API key for custom provider %q with `export %s=\"your-api-key\"`, or remove api_key_env from providers.%s if the endpoint needs no authentication. Run `neo doctor` to check your setup",
			env, name, env, name,
		)
	}
	return key, nil
}

// credentialHint is attached to 401/403 responses so the advice names the
// variable this backend actually reads.
func credentialHint(env, name string) string {
	env = strings.TrimSpace(env)
	if env == "" {
		return fmt.Sprintf("custom provider %s sends no API key; check providers.%s.api_key_env", name, name)
	}
	return "check " + env
}

// chatCompletionsEndpoint completes a custom provider endpoint. OpenAI-compatible
// clients are normally configured with a base URL such as https://host/v1 and
// append the chat-completions path themselves, so a base URL gets that path
// exactly once. An endpoint that already names the path is left untouched.
func chatCompletionsEndpoint(endpoint string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if strings.HasSuffix(trimmed, "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

// ensure the constructor satisfies the provider interface at compile time.
var _ llm.Provider = (*chatcompletions.Client)(nil)

// SessionIDPlaceholder is replaced in configured header values with a stable
// identifier for this client. OpenCode Go uses it to route a conversation's
// requests to the same backend and to reuse its prompt cache.
const SessionIDPlaceholder = "{session_id}"

// expandHeaders returns a copy of headers with SessionIDPlaceholder replaced.
// The copy keeps the caller's spec untouched, so the same spec can build more
// than one client.
func expandHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[key] = strings.ReplaceAll(value, SessionIDPlaceholder, sessionID())
	}
	return out
}

// sessionID returns a random, stable-per-process identifier. It is generated
// once so reconnects and retries reuse the same routing hint, which is what the
// header is for; Neo has no cross-process session key at the provider layer.
func sessionID() string {
	sessionOnce.Do(func() {
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			// A random id is a routing hint, not a security token. Falling back
			// to the PID keeps the header present and non-empty.
			generatedSessionID = "neo-" + strconv.Itoa(os.Getpid())
			return
		}
		generatedSessionID = "neo-" + hex.EncodeToString(raw[:])
	})
	return generatedSessionID
}

var (
	sessionOnce        sync.Once
	generatedSessionID string
)

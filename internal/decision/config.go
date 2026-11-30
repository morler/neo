// Package decision calls typed decision APIs independently of chat providers.
package decision

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Config is optional. A nonempty provider enables the decision tool.
type Config struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
	Endpoint string `yaml:"endpoint"`
}

type backend struct {
	endpoint string
	model    string
	keyEnv   string
}

func backendFor(provider string) backend {
	switch provider {
	case "typesafe":
		return backend{"https://api.typesafe.ai/v1/systemone", "jev-latest", "TYPESAFE_API_KEY"}
	case "openrouter":
		return backend{"https://openrouter.ai/api/v1/systemone", "typesafe/jev-1.13", "OPENROUTER_API_KEY"}
	case "openai":
		return backend{"https://api.openai.com/v1/decisions", "gpt-6-luna", "OPENAI_API_KEY"}
	}
	return backend{}
}

// Normalize validates settings without reading credentials or contacting a backend.
func (c *Config) Normalize() error {
	c.Provider = strings.TrimSpace(c.Provider)
	c.Model = strings.TrimSpace(c.Model)
	c.Endpoint = strings.TrimSpace(c.Endpoint)
	if c.Provider == "" {
		if c.Model != "" || c.Endpoint != "" {
			return fmt.Errorf("decision_model.provider is required when setting a decision model or endpoint")
		}
		return nil
	}
	if backendFor(c.Provider).keyEnv == "" {
		return fmt.Errorf("decision_model.provider must be typesafe, openrouter, or openai")
	}
	if c.Endpoint != "" && !validEndpoint(c.Endpoint) {
		return fmt.Errorf("decision_model.endpoint must be a full HTTPS URL (HTTP allowed on loopback), without user info or a fragment")
	}
	return nil
}

func validEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Contains(endpoint, "#") {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	return u.Scheme == "http" && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback())
}

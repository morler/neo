// Command request-probe is a serial, local measurement harness, not a Neo mode.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/owainlewis/neo/internal/llm"
)

type transport struct {
	next     http.RoundTripper
	attempts int
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.attempts++
	return t.next.RoundTrip(req)
}

type row struct {
	Request    int
	Kind       string
	Prefix     string
	Attempts   int
	Outcome    string
	Usage      *llm.Usage
	CacheRead  string
	CacheWrite string
}

type probe struct {
	transport *transport
	rows      []row
	header    [32]byte
	messages  [][32]byte
	chatSeen  bool
}

type provider struct {
	llm.Provider
	kind  string
	probe *probe
}

func digest(v any) [32]byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("cannot serialize local prefix")
	}
	return sha256.Sum256(b)
}

func (p *probe) prefix(req llm.Request) string {
	messages := make([][32]byte, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = digest(m)
	}
	req.Messages = nil
	header := digest(req)
	result := "initial"
	if p.chatSeen {
		result = "changed"
		if p.header == header && len(messages) >= len(p.messages) && slices.Equal(p.messages, messages[:len(p.messages)]) {
			result = "same"
			if len(messages) > len(p.messages) {
				result = "append"
			}
		}
	}
	p.header, p.messages, p.chatSeen = header, messages, true
	return result
}

func cacheState(n int) string {
	if n > 0 {
		return "nonzero"
	}
	return "unconfirmed"
}

func (p provider) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	m := p.probe
	r := row{Request: len(m.rows) + 1, Kind: p.kind, Prefix: "separate", Outcome: "ok", CacheRead: "unavailable", CacheWrite: "unavailable"}
	if p.kind == "main" {
		r.Prefix = m.prefix(req)
	}
	before := m.transport.attempts
	resp, err := p.Provider.Complete(ctx, req)
	r.Attempts = m.transport.attempts - before
	if err != nil {
		r.Outcome = "error"
	}
	if resp != nil {
		v := resp.Usage
		r.Usage = &v
		r.CacheRead = cacheState(v.CacheReadTokens)
		r.CacheWrite = cacheState(v.CacheCreationTokens)
	}
	m.rows = append(m.rows, r)
	return resp, err
}

func (r row) fields() []string {
	n := []string{"", "", "", ""}
	if u := r.Usage; u != nil {
		n = []string{fmt.Sprint(u.InputTokens), fmt.Sprint(u.CacheReadTokens), fmt.Sprint(u.CacheCreationTokens), fmt.Sprint(u.OutputTokens)}
	}
	return append([]string{fmt.Sprint(r.Request), r.Kind, r.Prefix, fmt.Sprint(r.Attempts), r.Outcome}, append(n, r.CacheRead, r.CacheWrite)...)
}

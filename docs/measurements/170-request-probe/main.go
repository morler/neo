package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/compact"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/anthropic"
)

type reply struct {
	status      int
	cacheFields string
}

type stub struct{ replies []reply }

// No socket, environment, headers or request body is inspected by this stub.
func (s *stub) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	if len(s.replies) == 0 {
		panic("unexpected transport attempt")
	}
	r := s.replies[0]
	s.replies = s.replies[1:]
	h := make(http.Header)
	body := "{}"
	if r.status == http.StatusTooManyRequests {
		h.Set("Retry-After", "0")
	}
	if r.status == http.StatusOK {
		body = fmt.Sprintf("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":20%s}}}\n\n", r.cacheFields) +
			"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"synthetic private response\"}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":3}}\n\n" +
			"data: {\"type\":\"message_stop\"}\n\n"
	}
	return &http.Response{StatusCode: r.status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func sample() ([]row, llm.Usage) {
	s := &stub{replies: []reply{
		{200, ",\"cache_read_input_tokens\":0,\"cache_creation_input_tokens\":0"},
		{429, ""}, {200, ""},
		{200, ",\"cache_read_input_tokens\":2,\"cache_creation_input_tokens\":0"},
		{200, ",\"cache_read_input_tokens\":7,\"cache_creation_input_tokens\":11"},
		{400, ""},
	}}
	t := &transport{next: s}
	p := &probe{transport: t}
	client := &anthropic.Client{Endpoint: "https://offline.invalid/messages", HTTP: &http.Client{Transport: t}, MaxRetries: 1, BaseDelay: time.Millisecond}
	a := agent.New(agent.Config{
		Provider: provider{client, "main", p}, Model: "synthetic-model",
		System: "synthetic private system", SystemBlocks: []llm.SystemBlock{{Text: "synthetic private system", Cache: true}},
		Compactor: &compact.Summarizer{Provider: provider{client, "summary", p}, Model: "synthetic-model", TriggerTokens: 1, KeepRecent: 3},
	})
	ctx := context.Background()
	for range 3 {
		if _, err := a.Send(ctx, "synthetic private user turn"); err != nil {
			panic("unexpected logical request error")
		}
	}
	// Force a failed ordinary request without starting a second compaction.
	if err := a.SetBackend(provider{client, "main", p}, "synthetic-model", compact.NoCompaction{}); err != nil {
		panic("backend setup failed")
	}
	if _, err := a.Send(ctx, "synthetic private failure turn"); err == nil {
		panic("missing expected failure")
	}
	if len(s.replies) != 0 {
		panic("unused stub responses")
	}
	return p.rows, a.Usage()
}

func report(w io.Writer, rows []row) error {
	csvw := csv.NewWriter(w)
	if err := csvw.Write([]string{"request", "kind", "local_prefix", "transport_attempts", "outcome", "input", "cache_read", "cache_write", "output", "cache_read_state", "cache_write_state"}); err != nil {
		return err
	}
	for _, r := range rows {
		if err := csvw.Write(r.fields()); err != nil {
			return err
		}
	}
	csvw.Flush()
	return csvw.Error()
}

func main() {
	rows, _ := sample()
	if err := report(os.Stdout, rows); err != nil {
		os.Exit(1)
	}
}

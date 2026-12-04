package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/owainlewis/neo/internal/llm"
)

func TestSample(t *testing.T) {
	rows, total := sample()
	want, err := os.ReadFile("example.csv")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := report(&out, rows); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatal("probe classifications, attempts or metrics differ from example")
	}
	var observed llm.Usage
	attempts := 0
	for _, r := range rows {
		attempts += r.Attempts
		if r.Usage == nil || r.Outcome != "ok" {
			continue
		}
		observed.InputTokens += r.Usage.InputTokens
		observed.CacheReadTokens += r.Usage.CacheReadTokens
		observed.CacheCreationTokens += r.Usage.CacheCreationTokens
		observed.OutputTokens += r.Usage.OutputTokens
	}
	if attempts != 6 || len(rows) != 5 {
		t.Fatalf("got %d logical requests and %d attempts", len(rows), attempts)
	}
	if total != observed || total != (llm.Usage{InputTokens: 80, CacheReadTokens: 9, CacheCreationTokens: 11, OutputTokens: 12}) || total.PromptTokens() != 100 {
		t.Fatalf("agent total %+v, probe total %+v", total, observed)
	}
}

func TestPrefix(t *testing.T) {
	var p probe
	req := llm.Request{Model: "one", Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "old"}}}}}
	if p.prefix(req) != "initial" || p.prefix(req) != "same" {
		t.Fatal("identical request did not preserve prefix")
	}
	req.Messages = append(req.Messages, llm.Message{Role: llm.RoleAssistant})
	if p.prefix(req) != "append" {
		t.Fatal("append not recognized")
	}
	req.Messages[0].Content[0].Text = "changed"
	if p.prefix(req) != "changed" {
		t.Fatal("previous message edit not recognized")
	}
	req.Model = "two"
	if p.prefix(req) != "changed" {
		t.Fatal("header change not recognized")
	}
}

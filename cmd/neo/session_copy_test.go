package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/session"
)

func TestForkEarlierSavedTurn(t *testing.T) {
	ctx := context.Background()
	t.Setenv("HOME", t.TempDir())
	store, err := session.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	src, err := store.Create(ctx, session.Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	provider := &llmtest.FakeProvider{}
	usage := llm.Usage{InputTokens: 11, OutputTokens: 5, CacheReadTokens: 3, CacheCreationTokens: 7}
	for range 3 {
		resp := llmtest.Text("answer")
		resp.Usage = usage
		provider.Responses = append(provider.Responses, resp)
	}
	ag := agent.New(agent.Config{Provider: provider, Model: "fake-model"})
	for _, prompt := range []string{"first", "second", "third"} {
		if _, err := ag.Send(ctx, prompt); err != nil {
			t.Fatal(err)
		}
		if err := saveChatSession(ctx, store, src, ag, nil, "/repo", ""); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(store.Dir(), src.Metadata.ID+".json")
	digest := func() [32]byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	before := digest()
	var stdout, stderr bytes.Buffer
	if code := runFork(ctx, []string{src.Metadata.ID, "--at", "2"}, stdio{out: &stdout, err: &stderr}); code != 0 {
		t.Fatalf("fork exited %d: %s", code, &stderr)
	}
	id := strings.TrimSpace(stdout.String())
	fork, err := store.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := llm.Usage{InputTokens: 22, OutputTokens: 10, CacheReadTokens: 6, CacheCreationTokens: 14}
	if id == src.Metadata.ID || fork.Usage != want || len(fork.Messages) != 4 || fork.Messages[2].Content[0].Text != "second" || fork.Metadata.CWD != "/repo" || fork.Metadata.Model != "fake-model" || fork.Metadata.Provider != src.Metadata.Provider || len(fork.TurnUsage) != 2 {
		t.Fatalf("bad fork: %+v", fork)
	}
	nested, err := store.Fork(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.Load(ctx, nested)
	if err != nil || child.Usage != usage || len(child.Messages) != 2 {
		t.Fatalf("nested fork: %+v, %v", child, err)
	}
	if digest() != before {
		t.Fatal("source bytes changed")
	}
}

package session

import (
	"testing"

	"github.com/owainlewis/neo/internal/llm"
)

func TestTurnCheckpointsAfterRewrite(t *testing.T) {
	user := func(text string) llm.Message {
		return llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: text}}}
	}
	old := user("old")
	var sess Session
	sess.RecordTranscript([]llm.Message{old}, llm.Usage{InputTokens: 2})
	sess.RecordTranscript([]llm.Message{old}, llm.Usage{InputTokens: 2})
	if len(sess.TurnUsage) != 1 {
		t.Fatalf("non-turn save changed checkpoints: %+v", sess.TurnUsage)
	}
	summary := user("summary")
	summary.TurnContinuation = true
	steer := user("steering")
	steer.TurnContinuation = true
	rewritten := []llm.Message{summary, user("retained"), steer, user("new")}
	sess.RecordTranscript(rewritten, llm.Usage{InputTokens: 8})
	if len(sess.TurnUsage) != 1 || sess.TurnUsage[0].MessageCount != 4 {
		t.Fatalf("stale checkpoints: %+v", sess.TurnUsage)
	}
	if ends := turnEnds(rewritten); len(ends) != 2 || ends[0] != 3 {
		t.Fatalf("steering or summary counted: %v", ends)
	}
	if _, ok := sess.usageAt(3); ok {
		t.Fatal("compaction recovered nonexistent usage")
	}
	next := append(rewritten, user("next"))
	sess.RecordTranscript(next, llm.Usage{InputTokens: 9})
	if usage, ok := sess.usageAt(4); !ok || usage.InputTokens != 8 {
		t.Fatalf("new prefix checkpoint lost: %+v", sess.TurnUsage)
	}
	sess.RecordTranscript(nil, llm.Usage{})
	if len(sess.TurnUsage) != 0 {
		t.Fatal("clear kept checkpoints")
	}
}

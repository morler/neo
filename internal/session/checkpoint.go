package session

import (
	"reflect"

	"github.com/owainlewis/neo/internal/llm"
)

// TurnUsage is the cumulative usage at the end of a saved turn.
type TurnUsage struct {
	MessageCount int       `json:"message_count"`
	Usage        llm.Usage `json:"usage"`
}

func turnEnds(messages []llm.Message) []int {
	var ends []int
	seen := false
	for i, msg := range messages {
		if startsTurn(msg) {
			if seen {
				ends = append(ends, i)
			}
			seen = true
		}
	}
	if seen {
		ends = append(ends, len(messages))
	}
	return ends
}

func (s *Session) usageAt(end int) (llm.Usage, bool) {
	for _, checkpoint := range s.TurnUsage {
		if checkpoint.MessageCount == end {
			return checkpoint.Usage, true
		}
	}
	return llm.Usage{}, false
}

// RecordTranscript updates the transcript at the CLI save boundary. Keep old
// checkpoints only while the old prefix is unchanged. Compaction and /clear
// replace it; usage for those old prefixes cannot be reassigned to the new one.
func (s *Session) RecordTranscript(messages []llm.Message, usage llm.Usage) {
	old := s.Messages
	s.Messages, s.Usage = messages, usage
	if len(old) == len(messages) && reflect.DeepEqual(old, messages) {
		return
	}
	if len(old) > len(messages) || (len(old) > 0 && !reflect.DeepEqual(old, messages[:len(old)])) {
		s.TurnUsage = nil
	}
	ends := turnEnds(messages)
	if len(ends) == 0 {
		return
	}
	// An unchanged saved prefix plus another user turn gives us one new
	// checkpoint, even if a failed response left the turn with only user text.
	s.TurnUsage = append(s.TurnUsage, TurnUsage{MessageCount: len(messages), Usage: usage})
}

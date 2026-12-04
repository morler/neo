package session

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/owainlewis/neo/internal/llm"
)

// startsTurn identifies visible transcript turns, not historical turn IDs.
// Tool-result messages are user-role on some backends and may include steering.
func startsTurn(msg llm.Message) bool {
	if msg.Role != llm.RoleUser || msg.TurnContinuation {
		return false
	}
	for _, b := range msg.Content {
		if b.Type == "tool_result" {
			return false
		}
	}
	for _, b := range msg.Content {
		if b.Type == "text" || b.Type == "image" {
			return true
		}
	}
	return msg.DisplayText != ""
}

// Fork copies the saved transcript and usage without transferring session state.
// A zero turn selects the end. Earlier turns require a saved usage checkpoint.
func (s *Store) Fork(ctx context.Context, id string, turn int) (string, error) {
	src, err := s.Load(ctx, id)
	if err != nil {
		return "", err
	}
	ends := turnEnds(src.Messages)
	if turn < 0 || turn > len(ends) {
		return "", fmt.Errorf("turn %d does not exist (saved transcript has %d turns)", turn, len(ends))
	}
	end, usage := len(src.Messages), src.Usage
	if turn > 0 && turn < len(ends) {
		end = ends[turn-1]
		var ok bool
		usage, ok = src.usageAt(end)
		if !ok {
			return "", fmt.Errorf("cannot fork at turn %d: no per-turn usage checkpoint; omit --at to fork the last turn", turn)
		}
	}
	fork := &Session{Metadata: src.Metadata, Messages: src.Messages[:end], Usage: usage}
	for _, checkpoint := range src.TurnUsage {
		if checkpoint.MessageCount <= end {
			fork.TurnUsage = append(fork.TurnUsage, checkpoint)
		}
	}
	fork.Metadata.ID = ""
	fork.Metadata.CreatedAt = time.Time{}
	fork.Metadata.UpdatedAt = time.Time{}
	if err := s.Save(ctx, fork); err != nil {
		return "", err
	}
	return fork.Metadata.ID, nil
}

// WriteMarkdown exports portable text and tool metadata, not replay data.
func WriteMarkdown(w io.Writer, s *Session) error {
	var out strings.Builder
	meta := s.Metadata
	title := meta.Title
	if strings.TrimSpace(title) == "" {
		title = "Untitled session"
	}
	fmt.Fprintf(&out, "# %s\n\nCreated: %s  \nUpdated: %s  \nProvider: %s  \nModel: %s\n\n",
		oneLine(title), meta.CreatedAt.UTC().Format(time.RFC3339), meta.UpdatedAt.UTC().Format(time.RFC3339), oneLine(meta.Provider), oneLine(meta.Model))
	turn := 0
	calls := map[string]string{}
	for _, msg := range s.Messages {
		if startsTurn(msg) {
			turn++
			fmt.Fprintf(&out, "## Turn %d\n\n", turn)
		}
		display := msg.Role == llm.RoleUser && strings.TrimSpace(msg.DisplayText) != ""
		chunks := []string{}
		if display {
			chunks = append(chunks, msg.DisplayText)
		}
		for _, block := range msg.Content {
			switch block.Type {
			case "text":
				if !display {
					chunks = append(chunks, block.Text)
				}
			case "tool_use":
				name := oneLine(block.Name)
				calls[block.ID] = name
				chunks = append(chunks, "Tool call: "+name)
			case "tool_result":
				name := calls[block.ToolUseID]
				if name == "" {
					name = "unknown tool"
				}
				status := "ok"
				if block.IsError {
					status = "error"
				}
				chunks = append(chunks, fmt.Sprintf("Tool result: %s (%s)", name, status))
			}
		}
		if len(chunks) == 0 {
			continue
		}
		fmt.Fprintf(&out, "**%s**\n\n", msg.Role)
		for _, line := range strings.Split(strings.Join(chunks, "\n\n"), "\n") {
			fmt.Fprintf(&out, "    %s\n", line)
		}
		out.WriteByte('\n')
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

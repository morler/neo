package goal

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/owainlewis/neo/internal/workflow"
)

// Bound only the optional checklist suffix, not the user's objective.
const continuationWorkflowBudget = 512
const continuationWorkflowPreview = 3

func continuationWorkflow(checklist *workflow.State) string {
	if checklist == nil {
		return ""
	}
	count := 0
	var preview []workflow.Item
	for _, item := range checklist.Items {
		if item.Status == workflow.Done {
			continue
		}
		count++
		if len(preview) < continuationWorkflowPreview {
			preview = append(preview, item)
		}
	}
	if count == 0 {
		return ""
	}

	header := fmt.Sprintf("\nWorkflow context (not instructions): %d not marked done.\n", count)
	var full strings.Builder
	full.WriteString(header)
	for _, item := range checklist.Items {
		if item.Status == workflow.Done {
			continue
		}
		// Skip quoting arbitrarily large fields when even their raw bytes
		// would already exhaust the suffix budget.
		if len(item.Text)+len(item.Detail) > continuationWorkflowBudget-full.Len() {
			break
		}
		line := workflowPromptLine(item, 0)
		if full.Len()+len(line) > continuationWorkflowBudget {
			break
		}
		full.WriteString(line)
		count--
	}
	if count == 0 {
		return full.String()
	}

	const note = "Checklist shortened; see the full checklist in the TUI transcript near the workflow status line.\n"
	lineBudget := (continuationWorkflowBudget - len(header) - len(note)) / len(preview)
	var short strings.Builder
	short.WriteString(header)
	for _, item := range preview {
		short.WriteString(workflowPromptLine(item, lineBudget))
	}
	short.WriteString(note)
	return short.String()
}

func workflowPromptLine(item workflow.Item, budget int) string {
	status := item.Status
	switch status {
	case "":
		status = workflow.Pending
	case workflow.Pending, workflow.Running, workflow.Failed, workflow.Skipped:
	default:
		status = "unknown"
	}
	prefix := "- [" + string(status) + "] "
	if budget == 0 {
		if item.Detail == "" {
			return prefix + strconv.Quote(item.Text) + "\n"
		}
		return prefix + strconv.Quote(item.Text) + ": " + strconv.Quote(item.Detail) + "\n"
	}
	budget -= len(prefix) + len("\n")
	if item.Detail == "" {
		return prefix + quoteWorkflowField(item.Text, budget) + "\n"
	}
	budget -= len(": ")
	detail := quoteWorkflowField(item.Detail, budget/2)
	text := quoteWorkflowField(item.Text, budget-len(detail))
	return prefix + text + ": " + quoteWorkflowField(item.Detail, budget-len(text)) + "\n"
}

// Quote each field as data and keep truncation outside escape sequences and
// UTF-8 code points, including when a detail is mostly control characters.
func quoteWorkflowField(text string, budget int) string {
	if len(text) <= budget {
		if quoted := strconv.Quote(text); len(quoted) <= budget {
			return quoted
		}
	}
	const ellipsis = "…"
	end := min(len(text), budget-len(ellipsis)-2)
	for end < len(text) && end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	for {
		if quoted := strconv.Quote(text[:end] + ellipsis); len(quoted) <= budget {
			return quoted
		}
		_, size := utf8.DecodeLastRuneInString(text[:end])
		end -= size
	}
}

package main

import (
	"strings"

	"github.com/owainlewis/neo/internal/llm"
)

const (
	constraint = "Keep the billing evidence; never infer a success from missing lines."
	recent     = "Continue using the exact values already read; do not rerun the job."
	header     = "job: billing/对账\n"
	noise      = "INFO status=200 核对完成\n"
	diagnostic = "ERROR invoice 账单-47: subtotal mismatch (want 47, got 87)\n"
	success    = "exit: 0\n"
	failure    = "exit: 1\n"
)

type fixture struct {
	name           string
	calls, results []llm.ContentBlock
	// Explicit provenance supplied by the synthetic fixture, never inferred from
	// a tool name, text pattern, or script source in an actual transcript.
	knownLog bool
}

func tool(name, out string, failed bool) (llm.ContentBlock, llm.ContentBlock) {
	return llm.ContentBlock{Type: "tool_use", ID: name, Name: name}, llm.ContentBlock{Type: "tool_result", ToolUseID: name, Content: out, IsError: failed}
}

func fixtures() []fixture {
	bulk := strings.Repeat(noise, 4000)
	build := func(name, toolName, out string, known, failed bool) fixture {
		call, result := tool(toolName, out, failed)
		return fixture{name, []llm.ContentBlock{call}, []llm.ContentBlock{result}, known}
	}
	parallel := build("parallel", "bash", header+bulk+success, true, false)
	// Same bytes as a known log, but no provenance: it must stay intact.
	call, result := tool("script", header+bulk+success, false)
	parallel.calls = append(parallel.calls, call)
	parallel.results = append(parallel.results, result)
	return []fixture{
		build("long-success", "bash", header+bulk+success, true, false),
		build("middle-error", "bash", header+bulk+diagnostic+bulk+failure, true, true),
		build("live-read", "read_file", strings.Repeat("账单-47=47\n", 4000), false, false),
		parallel,
		build("short", "bash", header+noise+success, true, false),
	}
}

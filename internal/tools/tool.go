package tools

import (
	"context"
	"fmt"
	"sort"

	"github.com/owainlewis/neo/internal/llm"
)

// MaxOutputBytes bounds what a single tool call contributes to the transcript,
// roughly 16k tokens. It is the one place that decides how much context a tool
// may spend: tools truncate or refuse at this size so the agent's final cap
// never has to fire.
const MaxOutputBytes = 64 * 1024

type Tool interface {
	Name() string
	Spec() llm.ToolSpec
	Run(ctx context.Context, input map[string]any) (string, error)
}

// ParallelTool is an optional capability for tools that are safe to execute
// alongside other parallel-safe calls from the same model response. Tools
// that do not implement it are always serial. The model never controls this
// decision.
type ParallelTool interface {
	ParallelSafe(input map[string]any) bool
}

type Registry struct {
	tools map[string]Tool
}

// NewFileTools builds the filesystem tools that share one view of what the
// agent has read. Each agent gets its own set, so a subagent's reads never
// satisfy the coordinator's edits.
func NewFileTools() []Tool {
	state := newFileState()
	return []Tool{ReadFile{State: state}, WriteFile{State: state}, EditFile{State: state}}
}

// ReadStateResetter is implemented by a tool that remembers what it delivered
// in the transcript. The registry resets that memory when the transcript it
// referred to is gone, so a notice can never point at content the model can no
// longer see.
type ReadStateResetter interface {
	ReadStateReset()
}

func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range ts {
		r.tools[t.Name()] = t
	}
	return r
}

// ReadStateReset forgets what the file tools have seen. The registry returns
// whether any file tool carries that state, so a caller can tell "nothing to
// reset" from "reset done".
func (r *Registry) ReadStateReset() bool {
	if r == nil {
		return false
	}
	reset := false
	for _, t := range r.tools {
		if s, ok := t.(ReadStateResetter); ok {
			s.ReadStateReset()
			reset = true
		}
	}
	return reset
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// ParallelSafe reports the tool's runtime-owned concurrency classification.
// Unknown and unclassified tools fail closed to serial execution.
func (r *Registry) ParallelSafe(name string, input map[string]any) bool {
	t, ok := r.Get(name)
	if !ok {
		return false
	}
	p, ok := t.(ParallelTool)
	return ok && p.ParallelSafe(input)
}

func (r *Registry) Specs() []llm.ToolSpec {
	names := r.Names()
	out := make([]llm.ToolSpec, 0, len(names))
	for _, name := range names {
		out = append(out, r.tools[name].Spec())
	}
	return out
}

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Filter keeps the named tools. A nil list means "no filter", which is what a
// caller that wants the whole surface passes; an empty, non-nil list means "no
// tools", which is a real state the caller must be able to observe. Treating
// both as "everything" is how a child that was deliberately left with nothing to
// call still came back with a full surface.
func (r *Registry) Filter(names []string) *Registry {
	if names == nil {
		return r
	}
	out := &Registry{tools: map[string]Tool{}}
	for _, n := range names {
		if t, ok := r.tools[n]; ok {
			out.tools[n] = t
		}
	}
	return out
}

func mustString(input map[string]any, key string) (string, error) {
	v, ok := input[key]
	if !ok {
		return "", fmt.Errorf("missing required input: %s", key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("input %s must be a string", key)
	}
	return s, nil
}

func optString(input map[string]any, key string) string {
	v, ok := input[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

// optBool reads a boolean flag. Only a real bool counts: a string like "true"
// is treated as absent, the same way optInt refuses a non-numeric string, so a
// caller cannot half-enable a mode through the wrong JSON type.
func optBool(input map[string]any, key string) bool {
	v, ok := input[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}

// optInt accepts JSON numbers (float64), ints, or numeric strings; returns 0
// if absent or unparseable.
func optInt(input map[string]any, key string) int {
	v, ok := input[key]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

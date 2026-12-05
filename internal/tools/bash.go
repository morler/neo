package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/tools/outputarchive"
)

// MaxBashOutputBytes bounds command output in memory while leaving enough of
// both ends to diagnose failures. Keeping it at MaxOutputBytes means bash does
// its own head+tail truncation rather than being cut to a prefix later, which
// would drop the error a failing command prints last.
const MaxBashOutputBytes = MaxOutputBytes

// DefaultBashTimeout bounds a command when neither the host nor the model asks
// for something else.
const DefaultBashTimeout = 2 * time.Minute

// MaxBashTimeout is the ceiling on a model-requested timeout. A cold build or a
// full test suite on a slow machine needs more than the default, but letting
// the model name any duration would let one call hold the agent indefinitely.
// Requests above the ceiling are clamped rather than rejected, so an
// over-eager number still runs the command instead of wasting a turn.
const MaxBashTimeout = 10 * time.Minute

// bashDescription is the whole description a session without the script tool
// sees, kept as a constant so a test can pin it byte for byte. The hint below
// is paid for on every request, so only a session that can act on it pays.
const bashDescription = "Run a shell command via /bin/bash -c. Returns bounded combined stdout+stderr, retaining the start and end when truncated. Use for git, tests, builds, file inspection beyond Read."

// bashScriptHint names the one decision a script exists to make: the next step
// depends on this command's output. It states when, not how, because the
// script's own description lists what it can call and repeating that list is
// how the two drift apart.
const bashScriptHint = " When the next step depends on this output, do it inside one script call instead of a second turn."

type Bash struct {
	Timeout time.Duration
	CWD     string
	// Archive stores oversized output so the model can read what a preview
	// omitted. The zero value keeps the previous rerun-only marker.
	Archive outputarchive.Store
	// ScriptAvailable adds the hint that one script call can act on this
	// command's output. It is set by the composition root that registers the
	// script tool, so a session without that tool pays nothing for the hint.
	ScriptAvailable bool
}

func (Bash) Name() string { return "bash" }

func (b Bash) Spec() llm.ToolSpec {
	maxSeconds := int(b.maxTimeout().Seconds())
	description := bashDescription
	if b.ScriptAvailable {
		description += bashScriptHint
	}
	return llm.ToolSpec{
		Name:        "bash",
		Description: description,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "string", "description": "Shell command to execute"},
				"timeout": map[string]any{
					"type":        "integer",
					"description": fmt.Sprintf("Optional wall-clock limit in seconds (default %d, maximum %d). Raise it for a slow build or a full test suite.", int(b.defaultTimeout().Seconds()), maxSeconds),
					"minimum":     1,
					"maximum":     maxSeconds,
				},
			},
			"required": []string{"command"},
		},
	}
}

// defaultTimeout is the limit for a call that does not request one.
func (b Bash) defaultTimeout() time.Duration {
	if b.Timeout <= 0 {
		return DefaultBashTimeout
	}
	return b.Timeout
}

// maxTimeout is the largest limit a call may ask for. A host that configures a
// longer default than the ceiling keeps it: clamping to MaxBashTimeout there
// would mean asking for more time yields less than saying nothing.
func (b Bash) maxTimeout() time.Duration {
	return max(MaxBashTimeout, b.defaultTimeout())
}

// timeoutFor resolves the model-supplied timeout. An unusable value is an error
// rather than a silent fallback to the default: a command that needs ten
// minutes would otherwise be killed at two and the model would never learn why.
func (b Bash) timeoutFor(input map[string]any) (time.Duration, error) {
	v, ok := input["timeout"]
	if !ok || v == nil {
		return b.defaultTimeout(), nil
	}
	var seconds float64
	switch n := v.(type) {
	case float64:
		seconds = n
	case int:
		seconds = float64(n)
	case int64:
		seconds = float64(n)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		// A number too large for a float64 is still a number, and ParseFloat
		// returns the saturated value with it; clamping it below beats
		// rejecting one spelling of "far too long" while accepting the rest.
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return 0, fmt.Errorf("input timeout must be a number of seconds, got %q", n)
		}
		seconds = parsed
	default:
		return 0, fmt.Errorf("input timeout must be a number of seconds, got %v", v)
	}
	if math.IsNaN(seconds) || seconds <= 0 {
		return 0, fmt.Errorf("input timeout must be a positive number of seconds, got %v", v)
	}
	// Clamp before converting: a duration is nanoseconds in an int64, so a
	// number of seconds beyond ~9.2e9 (or +Inf) overflows the conversion and
	// would come out negative, expiring the deadline before the command runs.
	ceiling := b.maxTimeout()
	if seconds >= ceiling.Seconds() {
		return ceiling, nil
	}
	// A positive number can still round to nothing: a Duration counts whole
	// nanoseconds, so 1e-10 seconds truncates to zero and the deadline expires
	// before the command starts. Saying so beats an instant cancellation the
	// model would read as the command being slow.
	d := time.Duration(seconds * float64(time.Second))
	if d <= 0 {
		return 0, fmt.Errorf("input timeout is too small to run a command, got %v seconds", v)
	}
	return d, nil
}

func (b Bash) Run(ctx context.Context, input map[string]any) (string, error) {
	cmd, err := mustString(input, "command")
	if err != nil {
		return "", err
	}
	timeout, err := b.timeoutFor(input)
	if err != nil {
		return "", err
	}
	run, err := b.execute(ctx, cmd, timeout)
	if err != nil {
		return run.out, err
	}
	if run.err == nil {
		recordTurnEvidence(ctx)
	}
	return run.out, run.err
}

// bashRun is the outcome of running one command: the capped output and, when
// the command failed or was stopped, the error to report.
type bashRun struct {
	out string
	err error
}

// execute starts the command, waits for it or its deadline, and turns whatever
// ended it into one error.
func (b Bash) execute(ctx context.Context, cmd string, timeout time.Duration) (bashRun, error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	start := time.Now()
	c := exec.Command("/bin/bash", "-c", cmd)
	if b.CWD != "" {
		c.Dir = b.CWD
	}
	configureProcessGroup(c)
	buf := newBoundedOutput(MaxBashOutputBytes, b.Archive)
	c.Stdout = &buf
	c.Stderr = &buf
	if err := c.Start(); err != nil {
		return bashRun{out: buf.String()}, fmt.Errorf("start bash command: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- c.Wait()
	}()

	var runErr error
	var ctxErr, parentErr error
	var stopped time.Duration
	select {
	case runErr = <-done:
	case <-ctx.Done():
		ctxErr = ctx.Err()
		// Record which deadline fired and how long the command had run now,
		// not after the wait below: a process that is slow to reap can outlive
		// the agent's budget, and then a command that really did outrun its
		// own timeout would be blamed on a deadline that had not yet expired
		// when it was killed, and reported as having run for the reap too.
		parentErr = parent.Err()
		stopped = time.Since(start)
		killProcessGroup(c)
		runErr = <-done
	}
	return bashRun{out: buf.String(), err: commandError(runErr, ctxErr, parentErr, stopped, timeout)}, nil
}

// commandError describes why a command did not succeed. The output stays in
// the caller's hands so the model still sees what ran.
func commandError(runErr, ctxErr, parentErr error, stopped, timeout time.Duration) error {
	if ctxErr != nil {
		if ctxErr == context.DeadlineExceeded {
			// The command's own deadline is not the only one: the agent's run
			// budget can expire first. Blaming the requested timeout then
			// tells the model a fast command was slow.
			if parentErr == context.DeadlineExceeded {
				return fmt.Errorf("bash command stopped after %s by the agent's deadline, before its %s timeout: %w", stopped.Round(time.Millisecond), timeout, ctxErr)
			}
			return fmt.Errorf("bash command exceeded timeout %s: %w", timeout, ctxErr)
		}
		return fmt.Errorf("bash command cancelled: %w", ctxErr)
	}
	if runErr == nil {
		return nil
	}
	// Surface as an error so the agent marks the tool_result with is_error=true.
	if ee, ok := runErr.(*exec.ExitError); ok {
		return fmt.Errorf("exit %d", ee.ExitCode())
	}
	return runErr
}

// outputMarkerReserve leaves room for the recovery marker inside the cap.
const outputMarkerReserve = 512

type boundedOutput struct {
	mu      sync.Mutex
	limit   int
	headCap int
	head    []byte
	tail    []byte
	// full keeps every byte written so an over-budget result can be archived
	// instead of silently losing the middle. It is populated only at the two
	// output boundaries; nothing else in the transcript sees it.
	full    []byte
	total   int
	archive outputarchive.Store
}

func newBoundedOutput(limit int, archive outputarchive.Store) boundedOutput {
	headCap := limit / 2
	return boundedOutput{limit: limit, headCap: headCap, archive: archive}
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	n := len(p)
	b.full = append(b.full, p...)
	b.total += n
	if remaining := b.headCap - len(b.head); remaining > 0 {
		keep := min(remaining, len(p))
		b.head = append(b.head, p[:keep]...)
		p = p[keep:]
	}
	if len(p) > 0 {
		// Reserve space for the truncation marker so String always remains
		// below the advertised limit.
		tailCap := max(0, b.limit-b.headCap-outputMarkerReserve)
		if len(p) >= tailCap {
			b.tail = append(b.tail[:0], p[len(p)-tailCap:]...)
		} else {
			b.tail = append(b.tail, p...)
			if len(b.tail) > tailCap {
				b.tail = append(b.tail[:0], b.tail[len(b.tail)-tailCap:]...)
			}
		}
	}
	return n, nil
}

func (b *boundedOutput) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.total <= len(b.head)+len(b.tail) {
		return string(append(append([]byte(nil), b.head...), b.tail...))
	}
	omitted := b.total - len(b.head) - len(b.tail)
	label := fmt.Sprintf("first %d and last %d bytes", len(b.head), len(b.tail))
	marker := fmt.Sprintf("\n\n[bash output truncated: omitted %d bytes; showing first %d and last %d bytes. "+
		"Rerun with output narrowed in the command itself, for example `| tail -n 200` or `| grep pattern`]\n\n",
		omitted, len(b.head), len(b.tail))
	if b.archive.Enabled() {
		if path, _, err := b.archive.Save(b.full); err == nil {
			marker = outputarchive.Marker(path, b.total, strings.Count(string(b.full), "\n")+1,
				len(b.head)+len(b.tail), strings.Count(string(b.head), "\n")+1+strings.Count(string(b.tail), "\n"), label)
		}
	}
	out := make([]byte, 0, len(b.head)+len(marker)+len(b.tail))
	out = append(out, b.head...)
	out = append(out, marker...)
	out = append(out, b.tail...)
	return string(out)
}

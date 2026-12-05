package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"

	"github.com/owainlewis/neo/internal/tools/outputarchive"
)

// DefaultRunTimeout bounds one program a script starts. A script that runs
// tests or a build needs longer than an ordinary command and shorter than the
// script's own deadline, so a hung program is reported as itself rather than as
// the script timing out.
const DefaultRunTimeout = 2 * time.Minute

// runResult separates what the program printed from how it ended, because a
// script usually wants both: the output decides the next step, and a non-zero
// exit is the fact that the step failed.
type runResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
}

// runBounded executes one program for `run()`. It is deliberately not bash: the
// argv form means a script passes arguments without a shell to re-split them,
// so a path with a space needs no quoting.
//
// Output is capped at MaxOutputBytes by keeping the middle out and both ends in:
// a failing test prints its error last, and a build prints its first error
// first, so a prefix-only cut would drop the one line that matters.
func runBounded(ctx context.Context, dir string, argv []string, timeout time.Duration, archive outputarchive.Store) (runResult, error) {
	if len(argv) == 0 {
		return runResult{}, errors.New("run needs a program name")
	}
	if timeout <= 0 {
		timeout = DefaultRunTimeout
	}
	parent := ctx
	runCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.Command(argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	configureProcessGroup(cmd)
	stdout := newBoundedOutput(MaxOutputBytes, archive)
	stderr := newBoundedOutput(MaxOutputBytes, archive)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return runResult{Stderr: err.Error(), Code: -1}, fmt.Errorf("run %s: %w", argv[0], err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		killProcessGroup(cmd)
		<-done
		if parent.Err() != nil {
			return runResult{Stdout: stdout.String(), Stderr: stderr.String(), Code: -1}, fmt.Errorf("run cancelled: %w", parent.Err())
		}
		return runResult{Stdout: stdout.String(), Stderr: stderr.String(), Code: -1}, fmt.Errorf("run exceeded timeout %s", timeout)
	}

	result := runResult{Stdout: stdout.String(), Stderr: stderr.String(), Code: 0}
	if waitErr != nil {
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) {
			// A non-zero exit is a result, not a Go error: the script decides
			// what to do with code != 0, which is the whole point of running a
			// check from inside one.
			result.Code = exit.ExitCode()
			return result, nil
		}
		return result, fmt.Errorf("run %s: %w", argv[0], waitErr)
	}
	return result, nil
}

// runHost exposes run() to a script. The arguments are read from the realm
// before the program starts, so nothing the script does afterwards changes what
// executes.
func (s Script) runHost(ctx context.Context) func(argv []string, timeout time.Duration) (runResult, error) {
	return func(argv []string, timeout time.Duration) (runResult, error) {
		return runBounded(ctx, s.CWD, argv, timeout, s.Archive)
	}
}

// runSummary renders what a program did as one line for the transcript, which
// is what a script prints when it only needs to know whether a check passed.
func (r runResult) summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "exit %d", r.Code)
	if out := strings.TrimSpace(r.Stdout); out != "" {
		b.WriteString("\nstdout:\n")
		b.WriteString(out)
	}
	if err := strings.TrimSpace(r.Stderr); err != "" {
		b.WriteString("\nstderr:\n")
		b.WriteString(err)
	}
	return b.String()
}

// runTool adapts run() for a script. Its argument is an argv array rather than a
// command line: the script passes a program and its arguments separately, so
// there is no shell to re-split a path and no quoting convention to discover.
//
// A non-zero exit is returned to the script as data, not thrown, because a check
// that fails is usually the information the script branched on to get here.
func (s Script) runTool(ctx context.Context, calls *subCallCounter) moejs.NativeFunc {
	parent, _ := CallMetadataFrom(ctx)
	return func(r *engine.Realm, _ engine.Value, args []engine.Value) (engine.Value, error) {
		argv, timeout, dir, err := runArgs(r, args)
		id := calls.next(parent.ToolUseID)
		// The start is reported before the program runs, because a command can
		// take minutes: a UI that only hears the end cannot show it as running,
		// and in code mode run() is how every test, build and git command
		// happens. The file tools report the same pair through hostTool.
		ReportSubCall(ctx, SubCall{
			ID: id, Name: "run", Args: map[string]any{"argv": argv},
		})
		report := func(text string, isErr bool) {
			ReportSubCall(ctx, SubCall{
				ID: id, Name: "run", Args: map[string]any{"argv": argv}, Text: text, IsError: isErr, Done: true,
			})
		}
		if err != nil {
			report(err.Error(), true)
			return engine.Undefined(), err
		}

		// The script decides whether it may start programs, and the composition
		// root decides whether the script exists at all. There is deliberately no
		// per-command approval here: Neo does not parse programs, so a matcher
		// that saw them could only look like containment it does not provide.
		result, runErr := runBounded(ctx, s.runDir(dir), argv, timeout, s.Archive)
		if runErr != nil {
			report(runErr.Error(), true)
			return engine.Undefined(), runErr
		}
		// A non-zero exit is the result of the command, not a failure of the call:
		// run() exists so a script can branch on a failing check. Reporting it as
		// an error made every failing `go test` inflate the session's tool-error
		// count, which is what the #91 measurement read as a mode defect.
		if result.Code == 0 {
			recordTurnEvidence(ctx)
		}
		report(result.summary(), false)

		value, convErr := r.FromGo(map[string]any{
			"stdout": result.Stdout,
			"stderr": result.Stderr,
			"code":   result.Code,
		})
		if convErr != nil {
			return engine.Undefined(), convErr
		}
		return value, nil
	}
}

// runArgs reads run(argv[, timeoutSeconds | options]) from the realm. Everything
// is converted before the program starts, so the script cannot change what runs.
func runArgs(r *engine.Realm, args []engine.Value) ([]string, time.Duration, string, error) {
	timeout := DefaultRunTimeout
	if len(args) == 0 {
		return nil, timeout, "", errors.New(`run needs an argv array, for example run(["go", "test", "./..."])`)
	}
	converted, ok := r.ToGo(args[0]).([]any)
	if !ok {
		return nil, timeout, "", errors.New("run's first argument must be an array of strings")
	}
	argv := make([]string, 0, len(converted))
	for _, item := range converted {
		text, ok := item.(string)
		if !ok {
			return nil, timeout, "", fmt.Errorf("run's argv must hold only strings, got %T", item)
		}
		argv = append(argv, text)
	}
	if len(args) == 1 {
		return argv, timeout, "", nil
	}
	raw := r.ToGo(args[1])
	// Every other global in a script takes a named-argument object, so the
	// obvious spelling is run([...], {timeout: 10, cwd: "..."}). The object has
	// two meanings here, so both are read rather than rejected: #130 for the
	// timeout, #139 for cwd. Ignoring a cwd the caller passed would run the
	// program in a directory it did not choose.
	if options, ok := raw.(map[string]any); ok {
		var dir string
		hasCwd := false
		if v, present := options["cwd"]; present && v != nil {
			text, isString := v.(string)
			if !isString {
				// A cwd error has to name cwd: the timeout hint would send the
				// caller to fix the one key that is already right.
				return nil, timeout, "", fmt.Errorf(`run's cwd must be a directory path, got %T: write run(["prog", "arg"], {cwd: ".", timeout: 10})`, v)
			}
			dir, hasCwd = text, true
		}
		key, named, present := runTimeoutOption(options)
		if !present {
			// A directory-only object (#139) or an empty object (#157) leaves
			// the default timeout in place.
			if hasCwd || len(options) == 0 {
				return argv, timeout, dir, nil
			}
			return nil, timeout, "", runOptionsError(options)
		}
		seconds, err := runSeconds(key, named)
		if err != nil {
			return nil, timeout, "", err
		}
		return argv, seconds, dir, nil
	}
	seconds, err := runSeconds("timeout", raw)
	if err != nil {
		return nil, timeout, "", err
	}
	return argv, seconds, "", nil
}

// runDir resolves a cwd the script passed against the script's own working
// directory, the same rule resolvePath uses for file tools, so "./sub" means one
// thing whether it reaches read_file or run(). An absolute path is taken as
// written, and an empty one keeps the script's directory.
func (s Script) runDir(dir string) string {
	if dir == "" {
		return s.CWD
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	if s.CWD == "" {
		return dir
	}
	return filepath.Join(s.CWD, dir)
}

// runTimeoutKeys are the object keys run() reads as a timeout, in precedence
// order. The second is the name the tool description uses, the first is what
// earlier versions read; both are accepted so a caller that followed either
// spelling is not told its number is the problem (#153).
var runTimeoutKeys = []string{"timeout", "timeoutSeconds"}

// runTimeoutOption returns the key the caller used, its value, and whether the
// object named a usable timeout at all. A nil value counts as absent, so
// {timeout: null, timeoutSeconds: 5} still runs with 5 seconds.
func runTimeoutOption(options map[string]any) (string, any, bool) {
	for _, key := range runTimeoutKeys {
		if v, present := options[key]; present && v != nil {
			return key, v, true
		}
	}
	return "", nil, false
}

// runOptionsError names what the object may hold. A caller that spelled the
// timeout differently needs that list; reporting "not a number of seconds"
// instead sends it to rewrite a value that was never wrong.
func runOptionsError(options map[string]any) error {
	unknown := make([]string, 0, len(options))
	for key := range options {
		if key == "cwd" || slices.Contains(runTimeoutKeys, key) {
			continue
		}
		unknown = append(unknown, key)
	}
	if len(unknown) == 0 {
		return errors.New(runTimeoutShapeHint("timeout"))
	}
	slices.Sort(unknown)
	return fmt.Errorf("%s; run()'s options object takes cwd, timeout or timeoutSeconds, got %s",
		runTimeoutShapeHint("timeout"), strings.Join(unknown, ", "))
}

// runTimeoutShapeHint names both accepted spellings. An error that only says
// "got map[string]interface {}" leaves the script to guess the convention, and
// the guess is what cost the calls in the first place.
func runTimeoutShapeHint(key string) string {
	return fmt.Sprintf(`run's %s must be a number of seconds: write run(["prog", "arg"], 10) or run(["prog", "arg"], {%s: 10})`, key, key)
}

// runSeconds reads run()'s timeout without demanding one Go type. A script that
// writes 10 and one that writes 10.5 mean the same thing; rejecting the integer
// spelling cost three calls in a measured run, so every numeric shape a JS
// number can arrive in is accepted. The ceiling is the script's own timeout,
// which already bounds the call.
func runSeconds(key string, v any) (time.Duration, error) {
	var seconds float64
	switch n := v.(type) {
	case float64:
		seconds = n
	case int:
		seconds = float64(n)
	case int64:
		seconds = float64(n)
	case int32:
		seconds = float64(n)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil {
			return 0, fmt.Errorf("%s, got %q", runTimeoutShapeHint(key), n)
		}
		seconds = parsed
	default:
		return 0, fmt.Errorf("%s, got %T", runTimeoutShapeHint(key), v)
	}
	if math.IsNaN(seconds) || seconds <= 0 {
		return 0, fmt.Errorf("run's %s must be a positive number of seconds, got %v", key, v)
	}
	// Clamp before converting: a Duration counts nanoseconds in an int64, so a
	// large number of seconds would overflow into a deadline that is already past.
	if seconds >= MaxBashTimeout.Seconds() {
		return MaxBashTimeout, nil
	}
	d := time.Duration(seconds * float64(time.Second))
	if d <= 0 {
		return 0, fmt.Errorf("run's %s is too small to start a program, got %v seconds", key, v)
	}
	return d, nil
}

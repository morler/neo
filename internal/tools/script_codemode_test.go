package tools_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/tools"
)

// codeModeScript builds the code-first surface: one script tool whose globals
// include run(). It mirrors what cmd/neo's registryFor assembles, so these tests
// cover the mode rather than a stand-in for it.
func codeModeScript(t *testing.T, dir string) tools.Script {
	t.Helper()
	files := append([]tools.Tool{
		tools.Grep{Root: dir, Absolute: true},
		tools.Glob{Root: dir, Absolute: true},
	}, tools.NewFileTools()...)
	s := tools.NewScript(files)
	s.CodeMode = true
	s.CWD = dir
	s.Session = &tools.ScriptSession{}
	return s
}

// TestSoloMergesReadDecideWrite is the criterion #91 pre-registered: one call
// reads, branches on what it read, and writes the result. It is the shape that
// three measurements of the default surface never produced.
func TestSoloMergesReadDecideWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, []byte("alpha\n// TODO: one\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := codeModeScript(t, dir)
	out, err := s.Run(context.Background(), map[string]any{"source": `
const hits = tools.grep({pattern: "TODO"}).split("\n").filter(Boolean);
if (hits.length !== 1) throw new Error("expected exactly one match, got " + hits.length);
const path = hits[0].split(":")[0];
const body = tools.read_file({path});
tools.edit_file({path, old_string: "TODO", new_string: "DONE"});
"merged: " + hits.length + " hit in " + body.split("\n").length + " lines"`})
	if err != nil {
		t.Fatalf("merged script failed: %v", err)
	}
	if !strings.HasPrefix(out, "merged: 1 hit") {
		t.Fatalf("result = %q, want the merged summary", out)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), "DONE") {
		t.Fatalf("the write did not happen inside the script: %q", updated)
	}
}

// TestSoloGlobFeedsReadFile is the prompt's own idiom: glob a pattern, then
// open what it returned. Before #98 the default surface handed back doubly
// joined paths, so this failed with a misleading "no such file" error and the
// model had no reason to blame the tool.
func TestSoloGlobFeedsReadFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("body of "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "c.txt"), []byte("body of c\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := codeModeScript(t, dir)
	out, err := s.Run(context.Background(), map[string]any{"source": `
const paths = tools.glob({pattern: "**/*.txt"}).split("\n").filter(Boolean);
const bodies = paths.map(p => tools.read_file({path: p}).split("\n")[0]);
paths.length + ":" + bodies.sort().join("|")`})
	if err != nil {
		t.Fatalf("glob -> read_file failed: %v", err)
	}
	// read_file prefixes each line with its number, so match on the bodies.
	for _, want := range []string{"body of a.txt", "body of b.txt", "body of c"} {
		if !strings.Contains(out, want) {
			t.Fatalf("result %q does not contain %q; glob handed back unusable paths", out, want)
		}
	}
	if !strings.HasPrefix(out, "3:") {
		t.Fatalf("result = %q, want all three paths read", out)
	}
}

// TestSoloRunReturnsExitCodeAsData covers run(): a failing check has to come
// back as a value a script can branch on, not as a thrown error that ends the
// call. Without this the mode cannot run tests at all.
func TestSoloRunReturnsExitCodeAsData(t *testing.T) {
	dir := t.TempDir()
	s := codeModeScript(t, dir)
	out, err := s.Run(context.Background(), map[string]any{"source": `
const ok = run(["sh", "-c", "echo fine; exit 0"]);
const bad = run(["sh", "-c", "echo broke >&2; exit 3"]);
"ok=" + ok.code + " okOut=" + ok.stdout.trim() + " bad=" + bad.code + " badErr=" + bad.stderr.trim()`})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	for _, want := range []string{"ok=0", "okOut=fine", "bad=3", "badErr=broke"} {
		if !strings.Contains(out, want) {
			t.Fatalf("result = %q, want it to contain %q", out, want)
		}
	}
}

// TestSoloKeepsGlobalStateAcrossCalls is the other half of the mode: state a
// call puts on globalThis is still there for the next one. A local const cannot
// be, because a kept runtime rejects a repeated declaration and every second
// script writes `const cwd = ...`; the mode keeps redeclaration working and
// persists through globalThis instead, which the prompt states.
func TestSoloKeepsGlobalStateAcrossCalls(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	if _, err := s.Run(context.Background(), map[string]any{"source": `globalThis.base = 40; globalThis.add = (n) => globalThis.base + n;`}); err != nil {
		t.Fatalf("declaring failed: %v", err)
	}
	out, err := s.Run(context.Background(), map[string]any{"source": `add(2)`})
	if err != nil {
		t.Fatalf("second call lost the state: %v", err)
	}
	if out != "42" {
		t.Fatalf("result = %q, want 42 from the earlier assignment", out)
	}
}

// TestSoloAllowsRepeatedLocalDeclarations is why state goes through globalThis.
// In a kept runtime a second `const cwd = ...` would otherwise be a SyntaxError
// before anything ran, which is exactly what one measured run hit eight times.
func TestSoloAllowsRepeatedLocalDeclarations(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	for i := 0; i < 3; i++ {
		out, err := s.Run(context.Background(), map[string]any{"source": `const cwd = "same"; let n = 1; cwd + n`})
		if err != nil {
			t.Fatalf("call %d failed on redeclaration: %v", i+1, err)
		}
		if out != "same1" {
			t.Fatalf("call %d = %q, want same1", i+1, out)
		}
	}
}

// TestSoloWithoutSessionStartsFresh pins the default: a Script with no Session
// keeps the documented behaviour of one call per runtime.
func TestSoloWithoutSessionStartsFresh(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	s.Session = nil
	if _, err := s.Run(context.Background(), map[string]any{"source": `const keep = 1;`}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(context.Background(), map[string]any{"source": `keep`}); err == nil {
		t.Fatal("a stateless script saw an earlier call's variable")
	}
}

// TestSoloSpecListsRunAndPersistence pins the description to the mode. The
// default description says nothing about run(); the model reads only this text,
// so a missing sentence is a capability it will not use.
func TestSoloSpecListsRunAndPersistence(t *testing.T) {
	solo := tools.Script{CodeMode: true}.Spec().Description
	for _, want := range []string{"run([", "globalThis"} {
		if !strings.Contains(solo, want) {
			t.Fatalf("solo description lacks %q", want)
		}
	}
	plain := tools.Script{}.Spec().Description
	if strings.Contains(plain, "run([") {
		t.Fatal("the default description offers run(), which it does not have")
	}
}

// TestSoloRunAcceptsEveryNumericTimeout covers a measured failure: a script that
// wrote run([...], 10) was rejected three times in one run because only a
// float64 was accepted. An integer and a string are the same request as 10.5.
func TestSoloRunAcceptsEveryNumericTimeout(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	for _, literal := range []string{"10", "10.5", `"10"`} {
		out, err := s.Run(context.Background(), map[string]any{
			"source": `run(["echo", "hi"], ` + literal + `).code`,
		})
		if err != nil {
			t.Fatalf("timeout %s was rejected: %v", literal, err)
		}
		if out != "0" {
			t.Fatalf("timeout %s: code = %q, want 0", literal, out)
		}
	}
}

// TestSoloRunAcceptsAnOptionsObject covers the shape the model writes first:
// every other global takes a named-argument object, so run([...], {timeout: 10})
// was the obvious spelling and each attempt died on
// "run's timeout must be a number of seconds, got map[string]interface {}".
// The object has only one meaning here, so it is read instead of rejected (#130).
func TestSoloRunAcceptsAnOptionsObject(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["echo", "hi"], {timeout: 5}).code`,
	})
	if err != nil {
		t.Fatalf("an options object was rejected: %v", err)
	}
	if out != "0" {
		t.Fatalf("code = %q, want 0", out)
	}
}

// An empty options object leaves both defaults in place (#157).
func TestSoloRunAcceptsEmptyOptions(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["pwd"], {}).stdout === run(["pwd"]).stdout`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != "true" {
		t.Fatalf("empty options changed the default directory: %s", out)
	}
}

// TestSoloRunTeachesTheTimeoutShape pins the other half: when the object names
// nothing run() can use, the error has to name a spelling that works. "got
// map[string]interface {}" alone leaves the script to guess the convention that
// it just got wrong.
func TestSoloRunTeachesTheTimeoutShape(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	for _, source := range []string{`run(["echo", "hi"], {timeout: "soon"})`, `run(["echo", "hi"], {timeout: null})`} {
		_, err := s.Run(context.Background(), map[string]any{"source": source})
		if err == nil {
			t.Fatalf("%s was accepted", source)
		}
		for _, want := range []string{"{timeout: 10}", `run(["prog", "arg"], 10)`} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q does not offer %q", err, want)
			}
		}
	}
}

// TestSoloRunAcceptsTimeoutSeconds is the measured failure behind #153: the
// tool description spells the argument timeoutSeconds, so a script that follows
// it wrote run([...], {timeoutSeconds: 30}) and was told its number was not a
// number of seconds. The key was never read.
func TestSoloRunAcceptsTimeoutSeconds(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["echo", "hi"], {timeoutSeconds: 5}).code`,
	})
	if err != nil {
		t.Fatalf("timeoutSeconds was rejected: %v", err)
	}
	if out != "0" {
		t.Fatalf("code = %q, want 0", out)
	}
}

// TestSoloRunAppliesTimeoutSecondsBesideCwd covers the silent half of #153: an
// object carrying both keys ran with the default timeout, because only the
// literal "timeout" was read. A one-second limit is the assertion the value
// reached the runner at all; the default is two minutes.
func TestSoloRunAppliesTimeoutSecondsBesideCwd(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `run(["bash", "-lc", "sleep 5"], {cwd: ".", timeoutSeconds: 1})`,
	})
	if err == nil {
		t.Fatal("a five-second command survived a one-second timeoutSeconds")
	}
	if !strings.Contains(err.Error(), "exceeded timeout 1s") {
		t.Fatalf("error %q does not report the timeoutSeconds limit", err)
	}
}

// TestSoloRunRejectsAnUnusableTimeoutSeconds keeps the alias from swallowing a
// bad value: a key run() reads must still be checked, and the error has to name
// the spelling the caller used.
func TestSoloRunRejectsAnUnusableTimeoutSeconds(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `run(["echo", "hi"], {timeoutSeconds: "soon"})`,
	})
	if err == nil {
		t.Fatal("an unparsable timeoutSeconds was accepted")
	}
	if !strings.Contains(err.Error(), "timeoutSeconds") {
		t.Fatalf("error %q does not name timeoutSeconds", err)
	}
}

// TestSoloRunPrefersTimeoutOverTimeoutSeconds pins the precedence the docs
// state: two keys in one object mean the caller is migrating, so the older
// spelling still decides and the alias only fills in when it is absent or null.
func TestSoloRunPrefersTimeoutOverTimeoutSeconds(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `run(["bash", "-lc", "sleep 2"], {timeout: 1, timeoutSeconds: 30})`,
	})
	if err == nil {
		t.Fatal("timeoutSeconds overrode timeout")
	}
	if !strings.Contains(err.Error(), "exceeded timeout 1s") {
		t.Fatalf("error %q does not report the timeout limit", err)
	}

	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["echo", "hi"], {timeout: null, timeoutSeconds: 5}).code`,
	})
	if err != nil {
		t.Fatalf("a null timeout hid the alias: %v", err)
	}
	if out != "0" {
		t.Fatalf("code = %q, want 0", out)
	}
}

// TestSoloRunNamesTheOptionsItReads is the other half of #153. A caller that
// misspells the key used to be told its value was not a number of seconds, which
// is a claim about a value that was never wrong. The error now lists the keys.
func TestSoloRunNamesTheOptionsItReads(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `run(["echo", "hi"], {seconds: 5})`,
	})
	if err == nil {
		t.Fatal("an object with no recognised key was accepted")
	}
	for _, want := range []string{"cwd", "timeout", "timeoutSeconds", "seconds"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q", err, want)
		}
	}
}

// TestSoloRunAcceptsACwd is the measured failure behind #139: a script wrote
// run(["ls", "-la"], {cwd: "/some/checkout"}), which the timeout error rejected
// even though the only thing wrong was that it did not also name a timeout.
//
// The target is a sibling of the script directory on purpose: an earlier version
// returned the script directory for an absolute cwd, and a test that used the
// script directory as the target would pass anyway.
func TestSoloRunAcceptsACwd(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "script")
	other := filepath.Join(root, "other")
	for _, d := range []string{dir, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := codeModeScript(t, dir)
	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["pwd"], {cwd: ` + strconv.Quote(other) + `}).stdout.trim()`,
	})
	if err != nil {
		t.Fatalf("a cwd without a timeout was rejected: %v", err)
	}
	if want := realPath(t, other); out != want {
		t.Fatalf("pwd = %q, want %q", out, want)
	}
}

// TestSoloRunResolvesACwdAgainstTheScriptDirectory keeps run() and the file tools
// on one rule: a relative directory is joined to the script's working directory
// rather than left to the process directory.
func TestSoloRunResolvesACwdAgainstTheScriptDirectory(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	s := codeModeScript(t, dir)
	out, err := s.Run(context.Background(), map[string]any{
		"source": `run(["pwd"], {cwd: "sub", timeout: 5}).stdout.trim()`,
	})
	if err != nil {
		t.Fatalf("a relative cwd was rejected: %v", err)
	}
	if want := realPath(t, sub); out != want {
		t.Fatalf("pwd = %q, want %q", out, want)
	}
}

// TestSoloRunRejectsAnInvalidCwd keeps the new key from becoming a silent one: a
// cwd that is not a string is reported as a cwd error, not as a timeout error.
func TestSoloRunRejectsAnInvalidCwd(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `run(["pwd"], {cwd: 5, timeout: 5})`,
	})
	if err == nil {
		t.Fatal("a numeric cwd was accepted")
	}
	if !strings.Contains(err.Error(), "cwd") {
		t.Fatalf("error %q does not mention cwd", err)
	}
}

// realPath resolves symlinks so the comparison holds on a platform whose temp
// directory lives behind one.
func realPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// TestSoloToolArgumentShapeIsTaught is the other measured failure, after #94
// changed the answer. tools.glob("*") used to report "missing required input:
// pattern", which sent the model to the arguments when the call shape was wrong;
// now the string binds to that tool's one required field, and a tool that cannot
// be guessed says so in terms the model can act on.
func TestSoloToolArgumentShapeIsTaught(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	out, err := s.Run(context.Background(), map[string]any{"source": `tools.glob("*")`})
	if err != nil {
		t.Fatalf("a bare string argument was rejected: %v", err)
	}
	if out != "no matches" {
		t.Fatalf("glob(*) = %q, want the empty-directory answer", out)
	}

	// write_file needs a path and a body, so the string cannot stand for it; the
	// error has to name the missing field rather than the call shape.
	_, err = s.Run(context.Background(), map[string]any{"source": `tools.write_file("out.txt")`})
	if err == nil {
		t.Fatal("an ambiguous bare string was accepted")
	}
	if !strings.Contains(err.Error(), "content") {
		t.Fatalf("error %q does not name what is missing", err)
	}
}

// TestSoloConsoleLogReachesTheResult covers a measured failure: a script that
// logged its findings and returned nothing lost them entirely, and the model saw
// "console is not defined" instead. The engine has no console, so the mode
// supplies one and joins its output to the result.
func TestSoloConsoleLogReachesTheResult(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	out, err := s.Run(context.Background(), map[string]any{
		"source": `console.log("first", 1); print("second"); "value"`,
	})
	if err != nil {
		t.Fatalf("console.log failed: %v", err)
	}
	for _, want := range []string{"first 1", "second", "value"} {
		if !strings.Contains(out, want) {
			t.Fatalf("result %q lacks %q", out, want)
		}
	}
}

// TestSoloConsoleOutputSurvivesAFailure keeps the debugging information a
// failing script printed: that is usually why it was printed.
func TestSoloConsoleOutputSurvivesAFailure(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{
		"source": `console.log("about to fail"); throw new Error("boom")`,
	})
	if err == nil {
		t.Fatal("expected the throw to surface")
	}
	if !strings.Contains(err.Error(), "about to fail") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error %q lost the printed line or the cause", err)
	}
}

// TestSoloFailingProgramIsNotAToolError separates the command's result from the
// call's outcome. run() exists so a script can branch on a failing check, and the
// schema says a non-zero code is data; reporting it as an error made every
// failing `go test` inflate the session's tool-error count, which is what the
// #91 measurement read as a defect of the mode rather than of the counter.
func TestSoloFailingProgramIsNotAToolError(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	var results []tools.SubCall
	ctx := tools.WithSubCallSink(context.Background(), func(sub tools.SubCall) {
		if sub.Done {
			results = append(results, sub)
		}
	})

	out, err := s.Run(ctx, map[string]any{
		"source": `const r = run(["sh", "-c", "exit 3"]); "code=" + r.code`,
	})
	if err != nil {
		t.Fatalf("a failing program ended the call: %v", err)
	}
	if out != "code=3" {
		t.Fatalf("result = %q, want the exit code as data", out)
	}
	if len(results) != 1 {
		t.Fatalf("sub-calls = %d, want 1", len(results))
	}
	if results[0].IsError {
		t.Fatal("a non-zero exit was reported as a tool error")
	}
}

// TestSoloUnstartableProgramIsAnError keeps the other side: when the program
// cannot run at all, that is a failure of the call, not a result to branch on.
func TestSoloUnstartableProgramIsAnError(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	var results []tools.SubCall
	ctx := tools.WithSubCallSink(context.Background(), func(sub tools.SubCall) {
		if sub.Done {
			results = append(results, sub)
		}
	})

	if _, err := s.Run(ctx, map[string]any{"source": `run(["/nonexistent/program"])`}); err == nil {
		t.Fatal("a program that cannot start did not fail the call")
	}
	if len(results) == 0 || !results[0].IsError {
		t.Fatal("a program that cannot start was not reported as an error")
	}
}

// TestBareStringArgumentBindsToTheRequiredField covers the most frequent mistake
// in the measured runs: a script mixes object tools, an array for run() and
// positionals for console, and writes tools.glob("*") by analogy. Binding the
// string to the tool's one required string field is what the model meant, and
// it costs no prompt bytes.
func TestBareStringArgumentBindsToTheRequiredField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, []byte("alpha\nTODO: beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := codeModeScript(t, dir)

	cases := []struct {
		source string
		want   string
	}{
		{`tools.glob("*").split("\n").filter(Boolean).length`, "1"},
		{`tools.grep("TODO").includes("TODO: beta")`, "true"},
		{`tools.read_file("` + path + `").includes("TODO: beta")`, "true"},
	}
	for _, c := range cases {
		out, err := s.Run(context.Background(), map[string]any{"source": c.source})
		if err != nil {
			t.Fatalf("%s failed: %v", c.source, err)
		}
		if out != c.want {
			t.Fatalf("%s = %q, want %q", c.source, out, c.want)
		}
	}
}

// TestBareStringKeepsTheObjectFormWorking makes sure the convenience did not
// replace the documented shape, and that the default mode behaves the same.
func TestBareStringKeepsTheObjectFormWorking(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, solo := range []bool{true, false} {
		var s tools.Script
		if solo {
			s = codeModeScript(t, dir)
		} else {
			files := append([]tools.Tool{
				tools.Grep{Root: dir},
				tools.Glob{Root: dir},
			}, tools.NewFileTools()...)
			s = tools.NewScript(files)
		}
		fromObject, err := s.Run(context.Background(), map[string]any{"source": `tools.glob({pattern: "*"})`})
		if err != nil {
			t.Fatalf("solo=%v object form failed: %v", solo, err)
		}
		fromString, err := s.Run(context.Background(), map[string]any{"source": `tools.glob("*")`})
		if err != nil {
			t.Fatalf("solo=%v string form failed: %v", solo, err)
		}
		if fromObject != fromString {
			t.Fatalf("solo=%v: object %q and string %q disagree", solo, fromObject, fromString)
		}
	}
}

// TestBareStringIsRejectedWhenItIsAmbiguous pins the limit: a tool needing more
// than the one string cannot be guessed, and guessing would run a write with a
// made-up body.
func TestBareStringIsRejectedWhenItIsAmbiguous(t *testing.T) {
	s := codeModeScript(t, t.TempDir())
	_, err := s.Run(context.Background(), map[string]any{"source": `tools.write_file("out.txt")`})
	if err == nil {
		t.Fatal("write_file accepted a bare string")
	}
	if !strings.Contains(err.Error(), "content") {
		t.Fatalf("error %q does not name what is missing", err)
	}
}

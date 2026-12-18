package commands

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miren.dev/runtime/api/app/app_v1alpha"
	"miren.dev/runtime/pkg/rpc"
	"miren.dev/runtime/pkg/ui"
)

func TestRunCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"console", nil, nil},
		{"single executable", []string{"date"}, []string{"date"}},
		{"ordinary arguments", []string{"echo", "hello   world", "O'Reilly"}, []string{"echo", "hello   world", "O'Reilly"}},
		{"variable argument stays literal", []string{"echo", "$HOME"}, []string{"echo", "$HOME"}},
		{"operator argument stays literal", []string{"grep", "-F", "|", "log"}, []string{"grep", "-F", "|", "log"}},
		{"find exec terminator", []string{"find", ".", "-name", "x", "-exec", "rm", "{}", ";"}, []string{"find", ".", "-name", "x", "-exec", "rm", "{}", ";"}},
		{"expr comparison", []string{"expr", "3", ">", "2"}, []string{"expr", "3", ">", "2"}},
		{"single shell expression", []string{"echo $HOME | wc -c"}, []string{"/bin/sh", "-c", "echo $HOME | wc -c"}},
		{"single command string", []string{"exit 7"}, []string{"/bin/sh", "-c", "exit 7"}},
		{"redirect is data", []string{"echo", "hi", ">", "/tmp/result"}, []string{"echo", "hi", ">", "/tmp/result"}},
		{"python code is data", []string{"python", "-c", "print('hi')"}, []string{"python", "-c", "print('hi')"}},
		{"SQL is data", []string{"psql", "-c", "SELECT * FROM users;"}, []string{"psql", "-c", "SELECT * FROM users;"}},
		{"URL is data", []string{"curl", "https://x/?a=1&b=2"}, []string{"curl", "https://x/?a=1&b=2"}},
		{"grep pattern is data", []string{"grep", "-E", "foo|bar", "log"}, []string{"grep", "-E", "foo|bar", "log"}},
		{"substitution is data", []string{"echo", "it's $HOME"}, []string{"echo", "it's $HOME"}},
		{"explicit shell", []string{"/bin/sh", "-c", "echo $HOME | wc -c"}, []string{"/bin/sh", "-c", "echo $HOME | wc -c"}},
		{"combined shell flags", []string{"sh", "-ec", "exit 7; echo unexpected"}, []string{"sh", "-ec", "exit 7; echo unexpected"}},
		{"shell option value", []string{"sh", "-o", "pipefail", "-c", "echo 'x' | cat"}, []string{"sh", "-o", "pipefail", "-c", "echo 'x' | cat"}},
		{"env shell", []string{"/usr/bin/env", "bash", "-c", "echo $HOME"}, []string{"/usr/bin/env", "bash", "-c", "echo $HOME"}},
		{"login shell flags", []string{"bash", "-lc", "echo $1", "unused", "word"}, []string{"bash", "-lc", "echo $1", "unused", "word"}},
		{"separate shell flags", []string{"bash", "-e", "-c", "echo $1", "unused", "word"}, []string{"bash", "-e", "-c", "echo $1", "unused", "word"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runCommand(tt.args); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("runCommand(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

func TestRunCommandExecutesShellExpression(t *testing.T) {
	args := runCommand([]string{`printf '%s' 'hello world' | wc -c`})
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "11" {
		t.Fatalf("pipeline output = %q, want 11", got)
	}
}

func TestRunCommandPreservesLiteralArguments(t *testing.T) {
	for _, literal := range []string{"O'Reilly book", "a # b", "a = b", ""} {
		t.Run(literal, func(t *testing.T) {
			args := runCommand([]string{"printf", "%s", literal})
			out, err := exec.Command(args[0], args[1:]...).Output()
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != literal {
				t.Fatalf("command output = %q, want %q", out, literal)
			}
		})
	}
}

func TestRunCommandPreservesExplicitShellExit(t *testing.T) {
	for _, args := range [][]string{
		{"sh", "-ec", "exit 7; echo unexpected"},
		{"bash", "-lc", "exit 7; echo unexpected"},
		{"bash", "-e", "-c", "exit 7; echo unexpected"},
	} {
		got := runCommand(args)
		out, err := exec.Command(got[0], got[1:]...).CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 7 || len(out) != 0 {
			t.Fatalf("%q: exit = %v, output = %q; want code 7 and no output", args, err, out)
		}
	}

	args := runCommand([]string{"bash", "-lc", `printf '%s' "$1"`, "unused", "two words"})
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil || string(out) != "two words" {
		t.Fatalf("positional argument output = %q, error = %v; want two words", out, err)
	}
}

// The compatibility fallback hinges on one distinction: a server that answered
// and does not offer app-runs (fall back to legacy exec) versus a server that
// is unreachable, wedged, or refusing us (surface the real error). Falling back
// on the wrong one would either retry an old protocol against a healthy current
// server or hide a transport failure behind a misleading legacy attempt.
func TestServerPredatesRunsOnlyForLookupFailures(t *testing.T) {
	const cap = "dev.miren.runtime/app-runs"
	const remote = "prod:8443"

	t.Run("capability absent falls back", func(t *testing.T) {
		err := rpc.NewResolveLookupError(cap, remote, "unknown object: "+cap)
		assert.True(t, serverPredatesRuns(err))
	})

	t.Run("a diagnostic-wrapped lookup error still falls back", func(t *testing.T) {
		// runsClient returns the error wrapped by RPCClient in a *ui.Diagnostic;
		// errors.Is must still reach the ResolveError through the wrap.
		lookup := rpc.NewResolveLookupError(cap, remote, "unknown object: "+cap)
		wrapped := &ui.Diagnostic{Summary: "old cluster", Cause: lookup}
		assert.True(t, serverPredatesRuns(wrapped))
	})

	notOldServer := []struct {
		name string
		err  error
	}{
		{"unreachable", rpc.NewResolveUnreachableError(cap, remote, 5*time.Second, errors.New("dial"))},
		{"went silent", rpc.NewResolveWentSilentError(cap, remote, 30*time.Second, errors.New("reset"))},
		{"no answer", rpc.NewResolveNoAnswerError(cap, remote, 8*time.Second, errors.New("timeout"))},
		{"unauthorized", rpc.NewResolveStatusError(cap, remote, 401)},
		{"unrelated error", errors.New("boom")},
	}
	for _, tc := range notOldServer {
		t.Run(tc.name+" does not fall back", func(t *testing.T) {
			assert.False(t, serverPredatesRuns(tc.err),
				"only a lookup failure means an old server; this must surface as-is")
		})
	}
}

// The server's truncation error crosses the RPC boundary as text, wrapped by
// the coordinator's proxy. It must be recognized there, and it must not be
// mistaken for "not ready yet" and retried.
func TestOutputTruncatedSurvivesTheProxy(t *testing.T) {
	err := errors.New("failed to attach on node 10.0.0.5:8443: attach: output truncated: 4096 bytes of output never reached the client")

	assert.True(t, outputTruncated(err))
	assert.False(t, attachTargetMissing(err), "a truncated stream is final, not a reason to retry the attach")
	assert.False(t, outputTruncated(errors.New("attach: container \"app\" of sandbox/x is not running yet")))
}

// `miren app attach` tells a truncated stream apart from other failures by
// type, so the wrapping has to keep both the type and the server's reason.
func TestRunOutputTruncatedError(t *testing.T) {
	cause := errors.New("attach: output truncated: 4096 bytes of output never reached the client")
	var err error = runOutputTruncatedError{runID: "run/x", cause: cause}

	var truncated runOutputTruncatedError
	assert.True(t, errors.As(err, &truncated))
	assert.ErrorIs(t, err, cause)
	assert.Contains(t, err.Error(), "miren logs run run/x")

	// Once the run's outcome is known it leads the message, so a script can
	// tell a truncated success from a truncated failure.
	err = runOutputTruncatedError{runID: "run/x", cause: cause, outcome: "it exited 0"}
	assert.Contains(t, err.Error(), "run run/x finished and it exited 0, but its output did not all reach this terminal")
	assert.ErrorIs(t, err, cause)
}

// endedRun serves one run that has already reached status, with an exit code
// only when code is set.
type endedRun struct {
	app_v1alpha.Runs
	status string
	code   *int32
}

func (e endedRun) GetRun(_ context.Context, state *app_v1alpha.RunsGetRun) error {
	info := &app_v1alpha.RunInfo{}
	info.SetId("run-1")
	info.SetStatus(e.status)
	if e.code != nil {
		info.SetExitCode(*e.code)
	}
	state.Results().SetRun(info)
	return nil
}

func TestReportRunExit(t *testing.T) {
	code := func(n int32) *int32 { return &n }
	for _, tt := range []struct {
		name    string
		run     endedRun
		code    int
		wantErr string
	}{
		{name: "succeeded", run: endedRun{status: "succeeded", code: code(0)}},
		{name: "command failed", run: endedRun{status: "failed", code: code(3)}, code: 3},

		// No exit code to pass on. Each has to be an error, or a script reads
		// the command's 0 as success.
		{name: "never started", run: endedRun{status: "failed"}, wantErr: "may never have started"},
		{name: "timed out", run: endedRun{status: "timed_out"}, wantErr: "timed out"},
		{name: "canceled", run: endedRun{status: "canceled"}, wantErr: "was canceled"},
		{name: "skipped", run: endedRun{status: "skipped"}, wantErr: "was skipped"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runs := app_v1alpha.NewRunsClient(rpc.LocalClient(app_v1alpha.AdaptRuns(tt.run)))
			ctx := &Context{Context: t.Context(), Log: slog.Default(), Stdout: io.Discard, Stderr: io.Discard}

			err := reportRunExit(ctx, runs, "run-1")
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.ErrorContains(t, err, "run-1")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.code, ctx.exitCode)
		})
	}
}

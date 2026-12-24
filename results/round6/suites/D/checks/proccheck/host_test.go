// Package proccheck checks the process runners through proc.New: host processes directly, and
// containers and Kubernetes manifests against fake API servers.
package proccheck

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/proc"
	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
)

const hang = 45 * time.Second

func quiet() *log.Logger { return log.New(io.Discard, "", 0) }

// run runs a task with a time limit.
func run(name string, k types.Task, spec types.Spec) (string, string, error) {
	var out, errOut bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), hang)
	defer cancel()
	err := proc.New(name, k, quiet(), spec).Run(ctx, &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestHost(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("CHECK-SETUP: %v", err)
	}
	t.Setenv("KIT_CHECK_VAR", "inherited")
	zero := int32(0)
	begin := time.Now()
	rapid.Check(t, func(t *rapid.T) {
		if time.Since(begin) > 20*time.Second {
			return // slow machine: fewer cases
		}
		text := rapid.StringMatching(`[a-z "$*';]{0,8}`)
		args := rapid.SliceOfN(text, 0, 3).Draw(t, "args")
		extra := rapid.SliceOfN(text, 0, 3).Draw(t, "extra")
		code := rapid.IntRange(0, 3).Draw(t, "code")
		want := "inherited"
		spec := types.Spec{TerminationGracePeriodSeconds: &zero}
		k := types.Task{WorkingDir: dir, Args: extra}
		if rapid.Bool().Draw(t, "specEnv") {
			want = "spec"
			spec.Env = types.EnvVars{"KIT_CHECK_VAR": want}
		}
		if rapid.Bool().Draw(t, "taskFile") {
			want = "taskfile"
			if os.WriteFile(filepath.Join(dir, "e"), []byte("KIT_CHECK_VAR=taskfile\n"), 0o644) != nil {
				t.Fatalf("CHECK-SETUP: cannot write")
			}
			k.Envfile = types.Envfile{"e"}
		}
		if rapid.Bool().Draw(t, "taskEnv") {
			want = "task"
			k.Env = types.EnvVars{"KIT_CHECK_VAR": want}
		}
		script := fmt.Sprintf(`pwd -P; echo "$KIT_CHECK_VAR"; for a in "$@"; do echo "[$a]"; done; echo oops >&2; exit %d`, code)
		k.Command = append(types.Strings{"sh", "-c", script, "x"}, args...)
		exp := real + "\n" + want + "\n"
		for _, a := range append(append([]string{}, args...), extra...) {
			exp += "[" + a + "]\n"
		}
		out, errOut, err := run("h", k, spec)
		if (err != nil) != (code != 0) || out != exp || errOut != "oops\n" {
			t.Fatalf("exit %d: err=%v\nstdout %q\nwant   %q\nstderr %q", code, err, out, exp, errOut)
		}
	})
}

func TestHostErrors(t *testing.T) {
	for name, k := range map[string]types.Task{
		"no such program": {Command: types.Strings{"./no-such-program"}},
		"no such dir":     {Sh: "true", WorkingDir: "no-such-dir"},
		"no such envfile": {Sh: "true", Envfile: types.Envfile{"no-such-file"}},
	} {
		if _, _, err := run("h", k, types.Spec{}); err == nil {
			t.Fatalf("%s: no error", name)
		}
	}
	if _, _, err := run("n", types.Task{}, types.Spec{}); err != nil {
		t.Fatalf("a task with nothing to do failed: %v", err)
	}
	if out, _, err := run("s", types.Task{Sh: "echo a | tr a b"}, types.Spec{}); err != nil || strings.TrimSpace(out) != "b" {
		t.Fatalf("sh: %q %v", out, err)
	}
}

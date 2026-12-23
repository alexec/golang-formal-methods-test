//dir: internal/proc

package proc

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func c38Alive(pid string) bool {
	data, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return false
	}
	s := string(data)
	return !strings.HasPrefix(s[strings.LastIndex(s, ")")+1:], " Z")
}

// A process that a job leaves in the background must stop when the job ends.
func TestC38JobLeavesNoProcessBehind(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	grace := int32(1)
	spec := types.Spec{TerminationGracePeriodSeconds: &grace}
	task := types.Task{Sh: "sleep 60 >/dev/null 2>&1 & echo $! > " + pidFile}
	if err := New("c38", task, log.New(io.Discard, "", 0), spec).Run(context.Background(), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(data))
	for i := 0; i < 300; i++ {
		if !c38Alive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = exec.Command("kill", "-9", pid).Run()
	t.Fatal("the background process still runs after the job")
}

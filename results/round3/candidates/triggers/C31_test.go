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

func c31Alive(pid string) bool {
	data, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return false
	}
	s := string(data)
	return !strings.HasPrefix(s[strings.LastIndex(s, ")")+1:], " Z")
}

// A stopped task must not leave a child behind that ignores SIGTERM.
func TestC31StopKillsChildThatIgnoresTerm(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	grace := int32(1)
	spec := types.Spec{TerminationGracePeriodSeconds: &grace}
	task := types.Task{Sh: `(trap "" TERM; exec sleep 60) >/dev/null 2>&1 &
sleep 0.3; echo $! > ` + pidFile + `.tmp; mv ` + pidFile + `.tmp ` + pidFile + `; wait`}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- New("c31", task, log.New(io.Discard, "", 0), spec).Run(ctx, io.Discard, io.Discard) }()

	var pid string
	for i := 0; i < 300 && pid == ""; i++ {
		time.Sleep(10 * time.Millisecond)
		data, _ := os.ReadFile(pidFile)
		pid = strings.TrimSpace(string(data))
	}
	if pid == "" {
		t.Fatal("child did not start")
	}
	cancel()
	<-done
	for i := 0; i < 300; i++ {
		if !c31Alive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = exec.Command("kill", "-9", pid).Run()
	t.Fatal("child still runs after the grace period")
}

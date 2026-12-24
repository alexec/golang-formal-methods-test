// Command harness drives the real workflow engine and records what it does.
// It gives no verdict: "encode" writes the recordings as data for engine.pml.
//
//	harness run <dir>                    run all scenarios, record into dir
//	harness child <scenario>             run one scenario in the current directory
//	harness encode <dir> <expected> <h>  write the recordings as a C header
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func main() {
	switch os.Args[1] {
	case "run":
		runAll(os.Args[2], os.Args[3:])
	case "child":
		child(os.Args[2])
	case "encode":
		encode(os.Args[2], os.Args[3], os.Args[4])
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(2)
	}
}

func runAll(dir string, only []string) {
	self, err := os.Executable()
	must(err)
	dir, err = filepath.Abs(dir)
	must(err)
	sem := make(chan bool, 14)
	// After a crash or a timeout the verdict is clear, so do not run the rest:
	// a change that makes every scenario hang must not take longer than the limit.
	giveUp := make(chan bool)
	var once sync.Once
	var wg sync.WaitGroup
	for _, s := range scenarios() {
		if len(only) > 0 && !strings.Contains(" "+strings.Join(only, " ")+" ", " "+s.name+" ") || len(only) == 0 && s.defect {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- true
			defer func() { <-sem }()
			select {
			case <-giveUp:
				return
			default:
			}
			d := filepath.Join(dir, s.name)
			for try := 0; !runOne(self, d, s, giveUp, &once); try++ {
				if try == 40 {
					must(fmt.Errorf("%s: no inotify instance", s.name))
				}
				time.Sleep(time.Second)
			}
		}()
	}
	wg.Wait()
}

// runOne returns false if the scenario has to run again
func runOne(self, d string, s *scenario, giveUp chan bool, once *sync.Once) bool {
	must(os.RemoveAll(d))
	must(os.MkdirAll(d, 0o755))
	must(os.WriteFile(filepath.Join(d, "trace"), nil, 0o644))
	must(os.WriteFile(filepath.Join(d, "values"), nil, 0o644))
	must(os.WriteFile(filepath.Join(d, "ev.sh"), []byte(prelude), 0o644))
	out, err := os.Create(filepath.Join(d, "out"))
	must(err)
	defer out.Close()
	cmd := exec.Command(self, "child", s.name)
	cmd.Dir = d
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "PWD="+d, "KD="+d, "HOME="+d, "KHOST=host", "KHOST2=host",
		"DOCKER_CONFIG="+d, "KUBECONFIG="+d+"/kubeconfig")
	if s.pty {
		closePty, err := attachPty(cmd, filepath.Join(d, "tty"))
		must(err)
		defer closePty()
	}
	must(cmd.Start())
	timer := time.AfterFunc(90*time.Second, func() { _ = cmd.Process.Kill() })
	done := make(chan bool)
	go func() {
		select {
		case <-done:
		case <-giveUp:
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = os.WriteFile(filepath.Join(d, "abandoned"), nil, 0o644)
				_ = cmd.Process.Kill()
			}
		}
	}()
	err = cmd.Wait()
	close(done)
	timer.Stop()
	if _, e := os.Stat(filepath.Join(d, "abandoned")); e == nil {
		return true
	}
	if cmd.ProcessState.ExitCode() == noInotify {
		return false
	}
	if err != nil && err != exec.ErrWaitDelay {
		record(d, "crash", "-", 0)
	}
	trace, _ := os.ReadFile(filepath.Join(d, "trace"))
	if strings.Contains(string(trace), "timeout ") || strings.Contains(string(trace), "crash ") {
		once.Do(func() { close(giveUp) })
	}
	return true
}

func record(dir, kind, task string, v int) {
	appendTo(filepath.Join(dir, "trace"), fmt.Sprintf("%s %s %d %d\n", kind, task, v, time.Now().UnixMilli()))
}

func appendTo(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	must(err)
	defer f.Close()
	_, err = f.WriteString(line)
	must(err)
}

// the start of every task script; a task records its own start and end
const prelude = `
ev() { echo "$1 $2 ${3:-0} $(date +%s%3N)" >> "$KD/trace"; }
val() { printf '%s\t%s\n' "$1" "$2" >> "$KD/values"; }
begin() {
  T=$1
  if [ -f "$KD/pid.$T" ] && kill -0 "$(cat "$KD/pid.$T")" 2>/dev/null; then ev overlap $T; fi
  echo $$ > "$KD/pid.$T.new"; mv "$KD/pid.$T.new" "$KD/pid.$T"
  N=$(cat "$KD/n.$T" 2>/dev/null || echo 0); N=$((N+1)); echo $N > "$KD/n.$T"
  ev start $T
}
finish() { ev end $T $1; exit $1; }
await() { i=0; while [ ! -e "$KD/$1" ] && [ $i -lt 1200 ]; do sleep 0.05; i=$((i+1)); done; }
# wait until $2 tasks have started
starts() { i=0; while [ $(grep -c '^start' "$KD/trace") -lt $1 ] && [ $i -lt 1200 ]; do sleep 0.05; i=$((i+1)); done; }
forever() { while :; do sleep 0.2; done; }
`

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
)

type obj = map[string]any

// task is one task of a scenario. The workflow JSON and the tables for the
// SPIN model both come from it, so the model does not trust the code's parser.
type task struct {
	n, d   string // name, dependencies
	sh     string // script body, between the start and the end record
	rc     string // shell expression for the exit code; $N is the run number
	svc    bool
	hook   bool   // only runs as a lifecycle hook
	noproc bool   // starts no process that records
	broken bool   // its command does not exist
	policy string // restartPolicy
	mutex  string
	sem    string
	ok     string // onSuccess
	bad    string // onFailure
	probe  string // "port" or "http": when a service becomes ready
	nok    int    // successes until ready
	nbad   int    // failures until the readiness probe stops the task
	nlive  int    // failures until the liveness probe stops the task
	extra  obj    // more JSON fields
}

type scenario struct {
	name      string
	tasks     []task
	req       string
	skip      []string // the tasksToSkip argument
	skipped   string   // the tasks that must be skipped
	seats     map[string]int
	gok, gbad string
	invalid   bool
	defect    bool // fails on the code of today: not part of the suite
	nostart   bool
	pty       bool
	ui        bool
	extra     obj
	setup     func(d *driver)
	drive     func(d *driver)
	after     func(d *driver)
}

type driver struct {
	s      *scenario
	dir    string
	cancel context.CancelFunc
	port   int
	log    *syncBuf
	extra  map[string]obj // JSON fields that need a run-time value, per task
	mu     sync.Mutex
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// noInotify is the exit code when the machine has no free inotify instance
// (128 per user, shared with all other jobs). That says nothing about the code.
const noInotify = 75

const patience = 40 * time.Second

func (d *driver) ev(kind, t string, v int) { record(d.dir, kind, t, v) }
func (d *driver) val(k string, v any) {
	appendTo(filepath.Join(d.dir, "values"), fmt.Sprintf("%s\t%s\n", k, strings.ReplaceAll(fmt.Sprint(v), "\n", "|")))
}
func (d *driver) touch(name string) {
	must(os.WriteFile(filepath.Join(d.dir, name), []byte("x"), 0o644))
}

func (d *driver) count(prefix string) int {
	data, _ := os.ReadFile(filepath.Join(d.dir, "trace"))
	return strings.Count("\n"+string(data), "\n"+prefix+" ")
}

// until records a timeout and stops the scenario if cond does not come true
func (d *driver) until(what string, cond func() bool) {
	for end := time.Now().Add(patience); !cond(); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			fmt.Println("harness: timeout:", what)
			d.ev("timeout", "-", 0)
			d.exit()
		}
	}
}
func (d *driver) wait(prefix string, n int) {
	d.until(fmt.Sprintf("%d of %q", n, prefix), func() bool { return d.count(prefix) >= n })
}
func (d *driver) stop() { d.ev("cancel", "-", 0); d.cancel() }

func (d *driver) pid(t string) int {
	data, _ := os.ReadFile(filepath.Join(d.dir, "pid."+t))
	p, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return p
}
func (d *driver) gone(t string) bool { return syscall.Kill(d.pid(t), 0) == syscall.ESRCH }
func (d *driver) waitDead(t string) {
	d.until(t+" to stop", func() bool { return d.gone(t) })
	d.ev("dead", t, 0)
}

func (d *driver) get(path string) (int, string) {
	resp, err := http.Get(fmt.Sprintf("http://localhost:%d%s", d.port, path))
	if err != nil {
		return 0, ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// phase reads the phase of a task from the UI server
func (d *driver) phase(t string) string {
	_, body := d.get("/dag")
	var g struct {
		Nodes map[string]struct{ Phase string }
	}
	_ = json.Unmarshal([]byte(body), &g)
	return g.Nodes[t].Phase
}
func (d *driver) waitPhase(t, p string) {
	d.until(t+" "+p, func() bool { return d.phase(t) == p })
}

func (d *driver) exit() {
	for _, t := range d.s.tasks {
		if p := d.pid(t.n); p > 1 {
			_ = syscall.Kill(-p, syscall.SIGKILL)
		}
	}
	os.Exit(0)
}

func freePort() int {
	l, err := net.Listen("tcp", "localhost:0")
	must(err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (d *driver) workflow() []byte {
	tasks := obj{}
	for _, t := range d.s.tasks {
		j := obj{}
		if !t.noproc {
			rc := t.rc
			if rc == "" {
				rc = "0"
			}
			j["sh"] = fmt.Sprintf(". \"$KD/ev.sh\"\nbegin %s\n%s\nfinish %s\n", t.n, t.sh, rc)
		}
		if t.d != "" {
			j["dependencies"] = fields(t.d)
		}
		if t.svc && t.probe == "" {
			j["type"] = "Service"
		}
		for k, v := range map[string]string{"restartPolicy": t.policy, "mutex": t.mutex, "semaphore": t.sem} {
			if v != "" {
				j[k] = v
			}
		}
		if t.ok != "" || t.bad != "" {
			j["lifecycle"] = obj{"onSuccess": t.ok, "onFailure": t.bad}
		}
		for _, x := range []obj{t.extra, d.extra[t.n]} {
			for k, v := range x {
				j[k] = v
			}
		}
		tasks[t.n] = j
	}
	wf := obj{"tasks": tasks, "terminationGracePeriodSeconds": 1}
	if d.s.seats != nil {
		wf["semaphores"] = d.s.seats
	}
	if d.s.gok != "" || d.s.gbad != "" {
		wf["lifecycle"] = obj{"onSuccess": d.s.gok, "onFailure": d.s.gbad}
	}
	for k, v := range d.s.extra {
		wf[k] = v
	}
	data, err := json.Marshal(wf)
	must(err)
	return data
}

func child(name string) {
	var s *scenario
	for _, x := range scenarios() {
		if x.name == name {
			s = x
		}
	}
	dir, err := os.Getwd()
	must(err)
	ctx, cancel := context.WithCancel(context.Background())
	d := &driver{s: s, dir: dir, cancel: cancel, log: &syncBuf{}, extra: map[string]obj{}}
	time.AfterFunc(patience+15*time.Second, func() {
		fmt.Println("harness: RunSubgraph did not return")
		d.ev("timeout", "-", 0)
		d.exit()
	})
	if s.ui {
		d.port = freePort()
	}
	if s.setup != nil {
		s.setup(d)
	}
	if s.tasks != nil {
		wf := &types.Workflow{}
		data := d.workflow()
		if err := json.Unmarshal(data, wf); err != nil {
			fmt.Println("unmarshal:", err)
			d.ev("crash", "-", 0)
			d.exit()
		}
		if s.drive != nil {
			go s.drive(d)
		}
		err := internal.RunSubgraph(ctx, cancel, d.port, false, log.New(d.log, "", 0), wf, fields(s.req), s.skip)
		v := 0
		if errors.Is(err, syscall.EMFILE) || err != nil && strings.Contains(err.Error(), "too many open files") {
			os.Exit(noInotify)
		}
		if err != nil {
			fmt.Println("returned:", err)
			v = 1
		}
		d.ev("return", "-", v)
		cancel()
		if !s.invalid {
			time.Sleep(time.Second)
		}
		for _, t := range s.tasks {
			if p := d.pid(t.n); p > 0 && !d.gone(t.n) {
				d.ev("alive", t.n, 0)
			}
		}
	}
	if s.after != nil {
		s.after(d)
	}
	_ = os.WriteFile("log", []byte(d.log.String()), 0o644)
	d.exit()
}

// attachPty gives cmd a terminal as stdout and copies what it gets to a file
func attachPty(cmd *exec.Cmd, out string) (func(), error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	var n, unlock int32
	fd := m.Fd()
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		return nil, e
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		return nil, e
	}
	s, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	f, err := os.Create(out)
	if err != nil {
		return nil, err
	}
	go func() { _, _ = io.Copy(f, m) }()
	cmd.Stdout = s
	return func() { s.Close(); m.Close(); f.Close() }, nil
}

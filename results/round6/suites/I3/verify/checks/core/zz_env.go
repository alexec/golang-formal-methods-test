package core

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func catS(a []string, b ...string) []string {
	var r []string
	r = append(r, a...)
	r = append(r, b...)
	return r
}

// The maps whose values share memory: a list of keys and a list of values.
type SM struct {
	K []string
	V [][]string
}

func (m SM) size() int { return len(m.K) }
func (m SM) get(k string) []string {
	for i, x := range m.K {
		if x == k {
			return slices.Clone(m.V[i])
		}
	}
	return nil
}
func (m *SM) set(k string, v []string) {
	for i, x := range m.K {
		if x == k {
			m.V[i] = slices.Clone(v)
			return
		}
	}
	m.K = append(m.K, k)
	m.V = append(m.V, slices.Clone(v))
}

type dispatches struct {
	K []string
	V []map[string]int
}

func (m dispatches) size() int { return len(m.K) }
func (m dispatches) get(k string) map[string]int {
	v, _ := m.get2(k)
	return v
}
func (m dispatches) get2(k string) (map[string]int, bool) {
	for i, x := range m.K {
		if x == k {
			return maps.Clone(m.V[i]), true
		}
	}
	return nil, false
}
func (m *dispatches) set(k string, v map[string]int) {
	for i, x := range m.K {
		if x == k {
			m.V[i] = maps.Clone(v)
			return
		}
	}
	m.K = append(m.K, k)
	m.V = append(m.V, maps.Clone(v))
}

type NM struct {
	K []string
	V []TaskNode
}

func (m NM) size() int { return len(m.K) }
func (m NM) get(k string) TaskNode {
	v, _ := m.get2(k)
	return v
}
func (m NM) get2(k string) (TaskNode, bool) {
	for i, x := range m.K {
		if x == k {
			return m.V[i], true
		}
	}
	return TaskNode{}, false
}
func (m *NM) set(k string, v TaskNode) {
	n := TaskNode{Name: v.Name, logFile: v.logFile, Phase: v.Phase, Message: v.Message, gen: v.gen,
		Task: types.Task{Type: v.Task.Type, RestartPolicy: v.Task.RestartPolicy, Log: v.Task.Log, Mutex: v.Task.Mutex}}
	for i, x := range m.K {
		if x == k {
			m.V[i] = n
			return
		}
	}
	m.K = append(m.K, k)
	m.V = append(m.V, n)
}

func tp(t types.Task) *types.Task { return &t }

type TM struct {
	K []string
	V []types.Task
}

func (m TM) size() int { return len(m.K) }
func (m TM) get(k string) types.Task {
	v, _ := m.get2(k)
	return v
}
func (m TM) get2(k string) (types.Task, bool) {
	for i, x := range m.K {
		if x == k {
			return m.V[i], true
		}
	}
	return types.Task{}, false
}

type logWriter struct {
	pre, suf string
	buffer   bytes.Buffer
	lines    []string
}

func (lw *logWriter) line(s string) { lw.lines = append(lw.lines, s) }

type Wf struct {
	Tasks     TM
	Lifecycle *types.Lifecycle
}

type Resp struct {
	StatusCode int
	Status     string
}

// Env is the world around the pieces of RunSubgraph: the trace of the effects, the
// variables of RunSubgraph, and the inputs of the scenario.
type Env struct {
	tr []string

	wf             Wf
	taskNames      []string
	tasksToSkip    []string
	subgraph       DAGN
	allRunning     bool
	graphCompleted bool
	lastRuns       dispatches
	node           TaskNode
	taskName       string

	cancelled   bool // ctx is cancelled
	cancelInRun bool // ctx is cancelled while the process runs
	runErr      bool
	createErr   bool
	acquireErr  bool
	skip        bool
	outcomes    []int // of the probes: an HTTP status, or 0 for no connection
	inProbe     bool
	capacity    int // of the channel events
	port        int // of the UI
	writeErr    bool
	startErr    bool
	pid         int
	stalledTime time.Duration
	cmd         Cmd
	defers      []int // the deferred calls of runTask
	urls        []string
}

func (ze *Env) ev(s string)   { ze.tr = append(ze.tr, s) }
func (ze *Env) send(s string) { ze.tr = append(ze.tr, "send:"+s) }
func (ze *Env) hook(s string) { ze.tr = append(ze.tr, "hook:"+s) }
func (ze *Env) get(s string)  { ze.tr = append(ze.tr, "get:"+s) }
func (ze *Env) sleep(d time.Duration) {
	switch d {
	case 1 * time.Second:
		ze.ev("sleep1")
	case 2 * time.Second:
		ze.ev("sleep2")
	case 3 * time.Second:
		ze.ev("sleep3")
	default:
		ze.ev("sleep")
	}
}
func (ze *Env) setStatus(p, m string) {
	ze.node.setStatus(p, m)
	ze.tr = append(ze.tr, "status:"+p)
}
func (ze *Env) nextGen() {
	ze.node.nextGen()
	ze.tr = append(ze.tr, "nextGen")
}
func (ze *Env) done() bool {
	return ze.cancelled || ze.inProbe && len(ze.outcomes) == 0
}
func (ze *Env) acquire(n int) error {
	ze.ev("acquire")
	if ze.acquireErr {
		return errors.New("acquire")
	}
	return nil
}
func (ze *Env) create(f string) error {
	ze.ev("create:" + f)
	if ze.createErr {
		return errors.New("create")
	}
	return nil
}
func (ze *Env) run() error {
	ze.ev("run")
	if ze.cancelInRun {
		ze.cancelled = true
	}
	if ze.runErr {
		return errors.New("run")
	}
	return nil
}
func (ze *Env) next() int {
	c := ze.outcomes[0]
	ze.outcomes = ze.outcomes[1:]
	return c
}
func (ze *Env) dial(n, addr string) error {
	ze.urls = append(ze.urls, n+" "+addr)
	c := ze.next()
	if c == 0 {
		return errors.New("dial")
	}
	return nil
}
func (ze *Env) httpGet(u string) (*Resp, error) {
	ze.urls = append(ze.urls, u)
	c := ze.next()
	if c == 0 {
		return nil, errors.New("get")
	}
	return &Resp{StatusCode: c}, nil
}
func (ze *Env) callback(ok bool) {
	if ok {
		ze.ev("ok")
	} else {
		ze.ev("fail")
	}
}

// count and index of an event in the trace
func (ze *Env) n(s string) int {
	c := 0
	for _, x := range ze.tr {
		if x == s {
			c++
		}
	}
	return c
}
func (ze *Env) at(s string) int {
	for i, x := range ze.tr {
		if x == s {
			return i
		}
	}
	return -1
}
func (ze *Env) last(s string) int {
	r := -1
	for i, x := range ze.tr {
		if x == s {
			r = i
		}
	}
	return r
}

// before: both happen, and the first a is before the first b
func (ze *Env) before(a, b string) bool {
	return ze.at(a) >= 0 && ze.at(b) >= 0 && ze.at(a) < ze.at(b)
}

func isP(p *types.Probe) bool { return p != nil }

// zDefers runs the deferred calls, the last one first.
func zDefers(ze *Env) {
	n := len(ze.defers)
	for k := range ze.defers {
		zDefer(ze, ze.defers[n-1-k])
	}
}

func (ze *Env) fileWrite(p []byte) (int, error) {
	ze.ev("write")
	if ze.writeErr {
		return 0, errors.New("write")
	}
	return len(p), nil
}
func (ze *Env) fileSync() error { ze.ev("sync"); return nil }

// The process of a host task.
type host struct {
	Task types.Task
	spec types.Spec
}

func (h *host) zzGrace() time.Duration { return 2 * time.Second }

type container struct {
	Task types.Task
	spec types.Spec
}

type Cmd struct {
	Path    string
	Args    []string
	Env     []string
	Dir     string
	Setpgid bool
}

func zzAbs(p string) (string, error) { return "/abs/" + p, nil }
func zzOsEnv() []string              { return []string{"A=os"} }
func zzCmd(path string, args ...string) *Cmd {
	return &Cmd{Path: path, Args: catS(nil, args...)}
}

func (ze *Env) start(c *Cmd) error {
	ze.ev("start")
	ze.cmd = Cmd{Path: c.Path, Args: catS(nil, c.Args...), Env: catS(nil, c.Env...), Dir: c.Dir, Setpgid: c.Setpgid}
	if ze.startErr {
		return errors.New("start")
	}
	return nil
}
func (ze *Env) wait() error {
	ze.ev("wait")
	if ze.runErr {
		return errors.New("run")
	}
	return nil
}
func (ze *Env) stopper(pid int) {
	if pid == ze.pid {
		ze.ev("stopper")
	}
}
func (ze *Env) find(pid int) error {
	if pid == -7 {
		ze.ev("group")
	}
	return nil
}
func (ze *Env) signal(s string) error {
	ze.ev(s)
	return nil
}

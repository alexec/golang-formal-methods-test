package core

import (
	"time"

	"github.com/kitproj/kit/internal/types"
)

func (ze *Env) lastStatus() string {
	r := ""
	for _, x := range ze.tr {
		switch x {
		case "status:waiting", "status:starting", "status:running", "status:succeeded", "status:failed", "status:cancelled", "status:skipped", "status:stalled", "status:pending":
			r = x
		}
	}
	return r
}

// ended: each lock and count is given back once, after the last status, and the
// main loop gets an event after it.
func (ze *Env) ended() bool {
	l := ze.last(ze.lastStatus())
	return ze.n("node.mu.Lock") == 1 && ze.n("node.mu.Unlock") == 1 && ze.n("wg.Done") == 1 && ze.at("wg.Done") > l && ze.at("node.mu.Unlock") > l &&
		ze.last("send:poison") > l && ze.n("cancel") >= 1 && ze.at("node.mu.Lock") == 0 &&
		ze.n("mu.Lock") == ze.n("mu.Unlock")
}

func job(t types.Task) *Env {
	ze := &Env{node: TaskNode{Name: "a", logFile: "l", Phase: "pending", Task: types.Task{Type: t.Type, RestartPolicy: t.RestartPolicy, Mutex: t.Mutex, Semaphore: t.Semaphore, Log: t.Log,
		Lifecycle: &types.Lifecycle{OnSuccess: "s", OnFailure: "f"}}}, taskName: "a"}
	ze.subgraph.Nodes.set("a", TaskNode{Name: "a"})
	ze.subgraph.Nodes.set("b", TaskNode{Name: "b"})
	ze.subgraph.Nodes.set("c", TaskNode{Name: "c"})
	ze.subgraph.Children.set("a", []string{"b", "out", "c"})
	return ze
}

func (ze *Env) childrenQueued() bool {
	return ze.n("send:child:b") == 1 && ze.n("send:child:c") == 1 && ze.n("send:child:out") == 0 && ze.before("nextGen", "send:child:b") && ze.before("nextGen", "send:child:c") && ze.node.gen == 1
}

func (ze *Env) noChildren() bool {
	return ze.n("send:child:b") == 0 && ze.n("send:child:c") == 0 && ze.node.gen == 0
}

//lean:ensures result
func C_TaskSuccess() bool {
	ze := job(types.Task{})
	runTask(ze)
	return ze.ended() && ze.n("run") == 1 && ze.before("status:waiting", "run") && ze.before("status:running", "run") && ze.before("run", "status:succeeded") &&
		ze.lastStatus() == "status:succeeded" && ze.n("status:failed") == 0 && ze.n("hook:s") == 1 && ze.n("hook:f") == 0 && ze.before("status:succeeded", "hook:s") &&
		ze.childrenQueued() && ze.before("status:succeeded", "send:child:b") && ze.n("send:run:a") == 0 && ze.n("create:l") == 1 && ze.before("create:l", "run") && ze.n("file.Close") == 1 && ze.before("run", "file.Close")
}

//lean:ensures result
func C_TaskFailNever() bool {
	ze := job(types.Task{})
	ze.runErr = true
	runTask(ze)
	return ze.ended() && ze.n("run") == 1 && ze.lastStatus() == "status:failed" && ze.n("status:succeeded") == 0 && ze.n("hook:f") == 1 && ze.n("hook:s") == 0 && ze.before("status:failed", "hook:f") &&
		ze.noChildren() && ze.n("send:run:a") == 0
}

func (ze *Env) restarted() bool {
	return ze.n("send:run:a") == 1 && ze.n("run") == 1 && (ze.before("sleep", "send:run:a") || ze.before("sleep1", "send:run:a") || ze.before("sleep2", "send:run:a") || ze.before("sleep3", "send:run:a"))
}

//lean:ensures result
func C_TaskFailRestart() bool {
	a := job(types.Task{RestartPolicy: "Always"})
	a.runErr = true
	runTask(a)
	b := job(types.Task{RestartPolicy: "OnFailure"})
	b.runErr = true
	runTask(b)
	return a.ended() && a.restarted() && a.noChildren() && a.lastStatus() == "status:failed" && a.n("hook:f") == 1 && b.ended() && b.restarted() && b.noChildren()
}

//lean:ensures result
func C_TaskSuccessRestart() bool {
	a := job(types.Task{RestartPolicy: "Always"})
	runTask(a)
	b := job(types.Task{RestartPolicy: "OnFailure"})
	runTask(b)
	return a.ended() && a.restarted() && a.childrenQueued() && a.n("hook:s") == 1 && b.ended() && b.n("send:run:a") == 0 && b.childrenQueued()
}

//lean:ensures result
func C_TaskSkip() bool {
	a := job(types.Task{Mutex: "m"})
	a.skip = true
	runTask(a)
	b := job(types.Task{})
	b.tasksToSkip = []string{"x", "a"}
	runTask(b)
	c := job(types.Task{})
	c.tasksToSkip = []string{"x"}
	runTask(c)
	return a.ended() && a.lastStatus() == "status:skipped" && a.n("run") == 0 && a.childrenQueued() && a.before("status:skipped", "send:child:b") && b.ended() && b.lastStatus() == "status:skipped" && b.n("run") == 0 && b.childrenQueued() && c.n("run") == 1
}

//lean:ensures result
func C_TaskMutex() bool {
	a := job(types.Task{Mutex: "m"})
	runTask(a)
	b := job(types.Task{Mutex: "m"})
	b.runErr = true
	runTask(b)
	c := job(types.Task{})
	runTask(c)
	return a.ended() && a.n("get:m") == 1 && a.n("mu.Lock") == 1 && a.before("mu.Lock", "run") && a.before("run", "mu.Unlock") && a.before("status:succeeded", "mu.Unlock") && a.before("mu.Lock", "status:running") && a.lastStatus() == "status:succeeded" &&
		b.ended() && b.n("mu.Unlock") == 1 && c.n("mu.Lock") == 0
}

//lean:ensures result
func C_TaskSemaphore() bool {
	a := job(types.Task{Semaphore: "m"})
	runTask(a)
	b := job(types.Task{Semaphore: "m", Mutex: "n"})
	b.acquireErr = true
	runTask(b)
	c := job(types.Task{})
	runTask(c)
	return a.ended() && a.n("get:m") == 1 && a.n("acquire") == 1 && a.n("sema.Release") == 1 && a.before("acquire", "run") && a.before("run", "sema.Release") && a.before("acquire", "status:running") && a.lastStatus() == "status:succeeded" &&
		b.ended() && b.n("run") == 0 && b.n("sema.Release") == 0 && b.lastStatus() == "status:failed" && b.noChildren() && b.n("mu.Unlock") == 1 && c.n("acquire") == 0
}

//lean:ensures result
func C_TaskCancelledBeforeStart() bool {
	a := job(types.Task{})
	a.cancelled = true
	runTask(a)
	return a.ended() && a.n("run") == 0 && a.lastStatus() == "" && a.noChildren() && a.n("send:run:a") == 0
}

//lean:ensures result
func C_TaskCancelledInRun() bool {
	a := job(types.Task{RestartPolicy: "Always"})
	a.cancelInRun = true
	a.runErr = true
	runTask(a)
	b := job(types.Task{})
	b.cancelInRun = true
	runTask(b)
	return a.ended() && a.lastStatus() == "status:cancelled" && a.n("status:failed") == 0 && a.noChildren() && a.n("send:run:a") == 0 && a.n("hook:f") == 0 && a.n("hook:s") == 0 &&
		b.ended() && b.lastStatus() == "status:cancelled" && b.n("status:succeeded") == 0 && b.noChildren() && b.n("hook:s") == 0
}

//lean:ensures result
func C_TaskLogFileError() bool {
	a := job(types.Task{})
	a.createErr = true
	runTask(a)
	return a.ended() && a.n("run") == 0 && a.lastStatus() == "status:failed" && a.noChildren()
}

//lean:ensures result
func C_TaskService() bool {
	a := job(types.Task{Type: types.TaskTypeService})
	a.cancelInRun = true
	runTask(a)
	b := job(types.Task{Type: types.TaskTypeService})
	b.node.Task.Ports = types.Ports{{ContainerPort: 1}}
	b.cancelInRun = true
	runTask(b)
	c := job(types.Task{Type: types.TaskTypeService})
	c.node.Task.LivenessProbe = &types.Probe{PeriodSeconds: 1}
	c.cancelInRun = true
	runTask(c)
	return a.before("status:running", "run") && a.childrenQueued() && a.before("send:child:b", "run") && a.before("status:running", "send:child:b") && a.n("probe:readyFunc") == 0 && a.n("probe:liveFunc") == 0 &&
		b.before("status:starting", "run") && b.n("status:running") == 0 && b.noChildren() && b.n("probe:readyFunc") == 1 && b.n("probe:liveFunc") == 0 &&
		c.n("probe:liveFunc") == 1 && c.n("probe:readyFunc") == 0
}

//lean:ensures result
func C_ReadyFunc() bool {
	a := job(types.Task{})
	z_readyFunc(a, true, nil)
	b := job(types.Task{})
	z_readyFunc(b, false, nil)
	return a.lastStatus() == "status:running" && a.n("status:running") == 1 && a.childrenQueued() && a.before("status:running", "send:child:b") && a.n("cancel") == 0 && a.n("send:poison") >= 1 &&
		b.lastStatus() == "status:failed" && b.noChildren() && b.n("cancel") == 1 && b.n("send:poison") >= 1
}

//lean:ensures result
func C_LiveFunc() bool {
	a := job(types.Task{})
	z_liveFunc(a, true, nil)
	b := job(types.Task{})
	z_liveFunc(b, false, nil)
	return a.lastStatus() == "" && a.n("cancel") == 0 && a.noChildren() && b.lastStatus() == "status:failed" && b.n("cancel") == 1 && b.noChildren()
}

//lean:ensures result
func C_SetNodeStatus() bool {
	a := job(types.Task{})
	z_setNodeStatus(a, "starting", "msg")
	return a.node.Phase == "starting" && a.node.Message == "msg" && a.before("status:starting", "send:poison") && a.n("stall-reset") >= 1
}

//lean:ensures result
func C_RestartCancelled() bool {
	a := job(types.Task{})
	a.cancelled = true
	z_restart(a)
	return a.n("send:run:a") == 0
}

// p and q are parents of a.
func graph(p, q string, pt, qt types.TaskType) *Env {
	ze := &Env{allRunning: true}
	ze.subgraph.Nodes.set("p", TaskNode{Name: "p", Phase: p, gen: 1, Task: types.Task{Type: pt}})
	ze.subgraph.Nodes.set("q", TaskNode{Name: "q", Phase: q, gen: 1, Task: types.Task{Type: qt}})
	ze.subgraph.Nodes.set("a", TaskNode{Name: "a", Phase: "pending"})
	ze.subgraph.Parents.set("a", []string{"p", "q"})
	return ze
}

func (ze *Env) started() bool {
	return ze.n("go") == 1 && ze.n("wg.Add") == 1 && ze.before("wg.Add", "go") && ze.n("doCancel:a") == 1 && ze.n("setCancel:a") == 1 && ze.before("doCancel:a", "setCancel:a") && ze.before("setCancel:a", "go") && ze.before("newctx", "setCancel:a")
}

func starts(p, q string, pt, qt types.TaskType) bool {
	a := graph(p, q, pt, qt)
	runEvent(a, childEvent("a"))
	b := graph(p, q, pt, qt)
	runEvent(b, "a")
	return a.started() && b.started() && !a.allRunning && !b.allRunning
}

func waits(p, q string, pt, qt types.TaskType) bool {
	a := graph(p, q, pt, qt)
	runEvent(a, childEvent("a"))
	b := graph(p, q, pt, qt)
	runEvent(b, "a")
	return len(a.tr) == 0 && len(b.tr) == 0 && a.lastRuns.size() == 0 && b.lastRuns.size() == 0
}

//lean:ensures result
func C_EventStarts() bool {
	return starts("succeeded", "succeeded", "Job", "Job") && starts("skipped", "succeeded", "Job", "Job") && starts("running", "stalled", "Service", "Service") && starts("succeeded", "running", "Job", "Service")
}

//lean:ensures result
func C_EventBlocked() bool {
	return waits("pending", "succeeded", "Job", "Job") && waits("succeeded", "pending", "Job", "Job") && waits("running", "succeeded", "Job", "Job") && waits("succeeded", "stalled", "Job", "Job") &&
		waits("failed", "succeeded", "Job", "Job") && waits("succeeded", "cancelled", "Job", "Job") && waits("starting", "succeeded", "Service", "Job") && waits("waiting", "succeeded", "Service", "Job") && waits("failed", "failed", "Service", "Service")
}

//lean:ensures result
func C_EventRoot() bool {
	a := graph("pending", "pending", "Job", "Job")
	runEvent(a, "p")
	return a.n("go") == 1 && a.n("doCancel:p") == 1 && a.n("setCancel:p") == 1
}

// Two parents that queue the child for the same runs start it once; a new run of a
// parent starts it again; a plain event always starts it.
//
//lean:ensures result
func C_EventOnce() bool {
	a := graph("succeeded", "succeeded", "Job", "Job")
	runEvent(a, childEvent("a"))
	runEvent(a, childEvent("a"))
	if a.n("go") != 1 {
		return false
	}
	a.subgraph.Nodes.set("q", TaskNode{Name: "q", Phase: "succeeded", gen: 2, Task: types.Task{Type: "Job"}})
	runEvent(a, childEvent("a"))
	if a.n("go") != 2 {
		return false
	}
	runEvent(a, childEvent("a"))
	if a.n("go") != 2 {
		return false
	}
	runEvent(a, "a")
	return a.n("go") == 3
}

//lean:ensures result
func C_Fresh() bool {
	d := &dispatches{}
	x := d.fresh("a", map[string]int{"p": 0})
	d.record("a", map[string]int{"p": 1, "q": 1})
	return x && !d.fresh("a", map[string]int{"p": 1, "q": 1}) && d.fresh("a", map[string]int{"p": 2, "q": 1}) && d.fresh("a", map[string]int{"p": 1, "q": 2}) && d.fresh("b", map[string]int{"p": 1})
}

func three(names []string, a, b, c TaskNode) *Env {
	ze := &Env{}
	for _, n := range names {
		ze.taskNames = append(ze.taskNames, n)
	}
	ze.subgraph.Nodes.set("a", a)
	ze.subgraph.Nodes.set("b", b)
	ze.subgraph.Nodes.set("c", c)
	return ze
}

func nd(n, phase string, ty types.TaskType, policy string) TaskNode {
	return TaskNode{Name: n, Phase: phase, Task: types.Task{Type: ty, RestartPolicy: policy}}
}

// exits: 0 = goes on, 1 = stops, 2 = stops and the graph is complete, 3 = all are running
func poison(names []string, a, b, c TaskNode) int {
	ze := three(names, a, b, c)
	runPoison(ze)
	switch {
	case ze.n("cancel") > 0 && ze.graphCompleted:
		return 2
	case ze.n("cancel") > 0:
		return 1
	case ze.graphCompleted:
		return -1
	case ze.allRunning:
		return 3
	}
	return 0
}

//lean:ensures result
func C_PoisonComplete() bool {
	p := nd("b", "pending", "Job", "")
	return poison([]string{"a"}, nd("a", "succeeded", "Job", ""), p, nd("c", "running", "Service", "")) == 2 &&
		poison([]string{"a", "b"}, nd("a", "succeeded", "Job", ""), nd("b", "skipped", "Job", ""), nd("c", "running", "Service", "")) == 2 &&
		poison([]string{"a", "b"}, nd("a", "succeeded", "Job", ""), p, nd("c", "succeeded", "Job", "")) == 0 &&
		poison([]string{"a"}, nd("a", "running", "Job", ""), nd("b", "succeeded", "Job", ""), nd("c", "succeeded", "Job", "")) == 0 &&
		poison([]string{"a"}, nd("a", "stalled", "Job", ""), nd("b", "succeeded", "Job", ""), nd("c", "succeeded", "Job", "")) == 0 &&
		poison([]string{"a"}, nd("a", "succeeded", "Job", "OnFailure"), p, nd("c", "succeeded", "Job", "")) == 2
}

//lean:ensures result
func C_PoisonRunning() bool {
	d := nd("c", "succeeded", "Job", "")
	return poison([]string{"a"}, nd("a", "running", "Service", ""), nd("b", "pending", "Job", ""), d) == 3 &&
		poison([]string{"a", "b"}, nd("a", "running", "Service", ""), nd("b", "succeeded", "Job", ""), d) == 3 &&
		poison([]string{"a", "b"}, nd("a", "stalled", "Service", ""), nd("b", "running", "Service", ""), d) == 3 &&
		poison([]string{"a", "b"}, nd("a", "running", "Service", ""), nd("b", "starting", "Service", ""), d) == 0 &&
		poison([]string{"a", "b"}, nd("a", "running", "Service", ""), nd("b", "running", "Job", ""), d) == 0 &&
		poison([]string{"a"}, nd("a", "succeeded", "Job", "Always"), nd("b", "succeeded", "Job", ""), d) == 3 &&
		poison([]string{"a"}, nd("a", "starting", "Service", ""), nd("b", "succeeded", "Job", ""), d) == 0
}

//lean:ensures result
func C_PoisonFailed() bool {
	d := nd("c", "succeeded", "Job", "")
	return poison([]string{"a"}, nd("a", "failed", "Job", ""), nd("b", "succeeded", "Job", ""), d) == 1 &&
		poison([]string{"a"}, nd("a", "pending", "Job", ""), nd("b", "failed", "Job", ""), d) == 1 &&
		poison([]string{"a", "b"}, nd("a", "succeeded", "Job", ""), nd("b", "failed", "Job", ""), d) == 1 &&
		poison([]string{"a"}, nd("a", "failed", "Service", ""), nd("b", "succeeded", "Job", ""), d) == 0 &&
		poison([]string{"a"}, nd("a", "failed", "Job", "OnFailure"), nd("b", "succeeded", "Job", ""), d) == 0 &&
		poison([]string{"a"}, nd("a", "cancelled", "Job", ""), nd("b", "succeeded", "Job", ""), d) == 0
}

//lean:ensures result
func C_PoisonNotRunning() bool {
	ze := three([]string{"a"}, nd("a", "starting", "Service", ""), nd("b", "succeeded", "Job", ""), nd("c", "succeeded", "Job", ""))
	ze.allRunning = true
	runPoison(ze)
	return !ze.allRunning && ze.n("cancel") == 0
}

func finish(completed bool, a, b string) (*Env, bool) {
	ze := three([]string{"a"}, nd("a", a, "Job", ""), nd("b", b, "Job", ""), nd("c", "succeeded", "Job", ""))
	ze.graphCompleted = completed
	ze.wf.Lifecycle = &types.Lifecycle{OnSuccess: "s", OnFailure: "f"}
	err := runFinish(ze)
	return ze, err != nil
}

//lean:ensures result
func C_Finish() bool {
	a, ea := finish(true, "succeeded", "skipped")
	b, eb := finish(false, "succeeded", "failed")
	c, ec := finish(false, "cancelled", "pending")
	d, ed := finish(true, "failed", "failed")
	return !ea && a.n("hook:s") == 1 && a.n("hook:f") == 0 && eb && b.n("hook:f") == 1 && b.n("hook:s") == 0 && !ec && c.n("hook:s") == 0 && c.n("hook:f") == 0 && ed && d.n("hook:f") == 1 && d.n("hook:s") == 0
}

func tk(name string, deps ...string) types.Task {
	return types.Task{Sh: name, Dependencies: catS(nil, deps...)}
}

// flow: d <- b, c <- a (a diamond), e depends on d, x is alone
func flow(names []string, skip []string) *Env {
	ze := &Env{taskNames: catS(nil, names...), tasksToSkip: catS(nil, skip...)}
	ze.wf.Tasks.K = []string{"e", "d", "c", "b", "a", "x"}
	ze.wf.Tasks.V = []types.Task{tk("e", "d"), tk("d", "b", "c"), tk("c", "a"), tk("b", "a"), tk("a"), {Sh: "x", Log: "xlog"}}
	return ze
}

//lean:ensures result
func C_StartGraph() bool {
	ze := flow([]string{"d"}, nil)
	if err := runStart(ze); err != nil {
		return false
	}
	g := ze.subgraph
	a := g.Nodes.get("a")
	d := g.Nodes.get("d")
	_, e := g.Nodes.get2("e")
	_, x := g.Nodes.get2("x")
	p := g.Parents.get("d")
	c := g.Children.get("a")
	return len(ze.tr) == 1 && ze.tr[0] == "send:run:a" && g.Nodes.size() == 4 && !e && !x && a.Name == "a" && a.Phase == "pending" && d.Name == "d" && a.logFile == "logs/a.log" &&
		len(p) == 2 && p[0] != p[1] && (p[0] == "b" || p[0] == "c") && (p[1] == "b" || p[1] == "c") && len(c) == 2 && c[0] != c[1] && len(g.Parents.get("a")) == 0 && len(g.Parents.get("b")) == 1
}

//lean:ensures result
func C_StartTwo() bool {
	ze := flow([]string{"x", "b"}, []string{"e"})
	err := runStart(ze)
	x := ze.subgraph.Nodes.get("x")
	return err == nil && ze.subgraph.Nodes.size() == 3 && ze.n("send:run:a") == 1 && ze.n("send:run:x") == 1 && len(ze.tr) == 2 && x.logFile == "xlog"
}

func startFails(ze *Env) bool {
	err := runStart(ze)
	return err != nil && len(ze.tr) == 0
}

//lean:ensures result
func C_StartErrors() bool {
	a := flow([]string{"d", "none"}, nil)
	b := flow([]string{"d"}, []string{"none"})
	c := flow([]string{"d"}, nil)
	c.wf.Tasks.V[5].Command = types.Strings{"x"}
	d := flow([]string{"d"}, nil)
	d.wf.Tasks.V[5].Dependencies = types.Strings{"none"}
	e := flow([]string{"d"}, nil)
	e.wf.Tasks.V[4].Dependencies = types.Strings{"e"}
	f := flow([]string{"d"}, nil)
	f.wf.Tasks.V[5].Dependencies = types.Strings{"x"}
	ra := startFails(a)
	rb := startFails(b)
	rc := startFails(c)
	rd := startFails(d)
	re := startFails(e)
	rf := startFails(f)
	return ra && rb && rc && rd && re && rf
}

func dagOf(edges ...string) *DAG {
	d := &DAG{Nodes: map[string]bool{}}
	for i, e := range edges {
		d.AddNode(e, true)
		if i%2 == 1 {
			d.AddEdge(edges[i-1], e)
		}
	}
	return d
}

//lean:ensures result
func C_NoCycle() bool {
	return len(dagOf().findCycle()) == 0 && len(dagOf("a", "b", "a", "c", "b", "d", "c", "d").findCycle()) == 0 && len(dagOf("c", "d", "b", "c", "a", "b", "a", "d").findCycle()) == 0
}

// the cycle starts and ends with one node, and each step of it is an edge
func cycle(d *DAG, n int) bool {
	c := d.findCycle()
	if len(c) != n+1 || c[0] != c[len(c)-1] {
		return false
	}
	for i, x := range c {
		if i > 0 {
			ok := false
			for _, y := range d.Children.get(c[i-1]) {
				ok = ok || x == y
			}
			if !ok {
				return false
			}
		}
	}
	return true
}

//lean:ensures result
func C_Cycle() bool {
	return cycle(dagOf("a", "a"), 1) && cycle(dagOf("a", "b", "b", "a"), 2) && cycle(dagOf("x", "a", "a", "b", "b", "c", "c", "a", "c", "y"), 3) && cycle(dagOf("a", "b", "a", "c", "c", "d", "d", "c"), 2)
}

//lean:ensures result
func C_DAG() bool {
	d := dagOf("a", "b", "a", "c", "b", "d", "c", "d", "d", "e")
	s := d.Subgraph([]string{"d"})
	t := d.Subgraph([]string{"b", "c"})
	u := d.Subgraph(nil)
	p := d.Parents.get("d")
	n := NewDAG("w")
	return len(s) == 4 && s["a"] && s["b"] && s["c"] && s["d"] && len(t) == 3 && t["a"] && t["b"] && t["c"] && len(u) == 0 && len(p) == 2 && n.Name == "w" && len(n.Nodes) == 0 && len(d.Nodes) == 5
}

//lean:ensures result
func C_Stall() bool {
	for _, p := range []string{"starting", "running"} {
		n := &TaskNode{Phase: p}
		_, ok := n.markStalled(3 * time.Second)
		if !ok || n.Phase != "stalled" {
			return false
		}
		_, again := n.markStalled(3 * time.Second)
		if again || n.Phase != "stalled" {
			return false
		}
		q, ok2 := n.unstall()
		if !ok2 || q != p || n.Phase != p {
			return false
		}
		_, ok3 := n.unstall()
		if ok3 || n.Phase != p {
			return false
		}
	}
	for _, p := range []string{"pending", "waiting", "succeeded", "failed", "cancelled", "skipped"} {
		n := &TaskNode{Phase: p, Message: "m"}
		_, ok := n.markStalled(3 * time.Second)
		_, ok2 := n.unstall()
		if ok || ok2 || n.Phase != p || n.Message != "m" {
			return false
		}
	}
	return true
}

//lean:ensures result
func C_Node() bool {
	n := &TaskNode{}
	n.setStatus("running", "m")
	n.nextGen()
	n.nextGen()
	return n.getPhase() == "running" && n.getMessage() == "m" && n.getGen() == 2
}

func title(a, b, c TaskNode) string {
	ze := three(nil, a, b, c)
	return workflowTitle("w", ze.subgraph.Nodes)
}

//lean:ensures result
func C_Title() bool {
	d := nd("c", "succeeded", "Job", "")
	return workflowTitle("w", NM{}) == "kit w" && title(nd("a", "succeeded", "Job", ""), nd("b", "skipped", "Job", ""), d) == "kit w: done" &&
		title(nd("a", "running", "Service", ""), nd("b", "stalled", "Service", ""), d) == "kit w: ready" && title(nd("a", "running", "Job", ""), nd("b", "pending", "Service", ""), d) == "kit w: starting (1/3)" &&
		title(nd("a", "running", "Service", ""), nd("b", "starting", "Service", ""), d) == "kit w: starting (2/3)" &&
		title(nd("a", "failed", "Job", ""), nd("b", "running", "Service", ""), d) == "kit w: failed (a)" && title(nd("a", "failed", "Job", ""), nd("b", "failed", "Service", ""), d) == "kit w: failed (2)"
}

//lean:ensures result
func C_Color() bool {
	for _, s := range []string{"", "a", "b", "build", "zzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		if code(s) < 30 || code(s) > 255 {
			return false
		}
	}
	return code("a") != code("b")
}

//lean:ensures result
func C_LogWriter() bool {
	lw := &logWriter{pre: "<", suf: ">"}
	n, err := lw.Write([]byte("ab\ncd"))
	if err != nil || n != 5 || len(lw.lines) != 1 || lw.lines[0] != "<ab>\n" {
		return false
	}
	m, err2 := lw.Write([]byte("e\n\n"))
	return err2 == nil && m == 3 && len(lw.lines) == 3 && lw.lines[1] == "<cde>\n" && lw.lines[2] == "<>\n"
}

func probeRun(out []int, s, f int32, http bool) *Env {
	ze := &Env{inProbe: true}
	for _, o := range out {
		ze.outcomes = append(ze.outcomes, o)
	}
	if http {
		probeLoop(ze, types.Probe{HTTPGet: &types.HTTPGetAction{Port: 81, Path: "/h"}, SuccessThreshold: s, FailureThreshold: f, PeriodSeconds: 1, InitialDelaySeconds: 2})
	} else {
		probeLoop(ze, types.Probe{TCPSocket: &types.TCPSocketAction{Port: 82}, SuccessThreshold: s, FailureThreshold: f, PeriodSeconds: 1, InitialDelaySeconds: 2})
	}
	return ze
}

func probed(out []int, s, f int32, http bool, ok, fail int) bool {
	ze := probeRun(out, s, f, http)
	return ze.n("ok") == ok && ze.n("fail") == fail && len(ze.urls) == len(out) && ze.n("sleep2") == 1 && ze.at("sleep2") == 0 && ze.n("sleep1") == len(out)
}

//lean:ensures result
func C_ProbeTCP() bool {
	u := probeRun([]int{1}, 1, 2, false)
	return u.urls[0] == "tcp localhost:82" && probed([]int{1}, 1, 2, false, 1, 0) && probed([]int{0, 0}, 1, 2, false, 0, 1) && probed([]int{0, 1, 0}, 2, 2, false, 0, 0) &&
		probed([]int{1, 0, 1}, 2, 2, false, 0, 0) && probed([]int{1, 0, 1, 1}, 2, 2, false, 1, 0) && probed([]int{0, 0, 1, 0, 0}, 1, 2, false, 1, 2) && probed([]int{1, 1, 1}, 1, 2, false, 1, 0) && probed([]int{0}, 1, 1, false, 0, 1) &&
		probed([]int{0, 0}, 1, 3, false, 0, 0)
}

//lean:ensures result
func C_ProbeHTTP() bool {
	u := probeRun([]int{200}, 1, 1, true)
	return u.urls[0] == "http://localhost:81/h" && probed([]int{200}, 1, 1, true, 1, 0) && probed([]int{299}, 1, 1, true, 1, 0) && probed([]int{300}, 1, 1, true, 0, 1) && probed([]int{500}, 1, 1, true, 0, 1) && probed([]int{0}, 1, 1, true, 0, 1)
}

//lean:ensures result
func C_ProbeCancelled() bool {
	ze := &Env{cancelled: true, inProbe: true, outcomes: []int{1}}
	probeLoop(ze, types.Probe{TCPSocket: &types.TCPSocketAction{Port: 82}})
	return len(ze.urls) == 0 && ze.n("ok") == 0 && ze.n("fail") == 0
}

// With a UI each status goes to it; without one nothing is sent, as nobody reads.
//
//lean:ensures result
func C_UI() bool {
	a := job(types.Task{})
	a.port = 8080
	runTask(a)
	b := job(types.Task{})
	runTask(b)
	return a.n("ui") >= 3 && b.n("ui") == 0
}

//lean:ensures result
func C_StallTimer() bool {
	a := job(types.Task{})
	a.port = 1
	a.node.Phase = "running"
	z_stall(a)
	b := job(types.Task{})
	b.port = 1
	b.node.Phase = "succeeded"
	z_stall(b)
	return a.node.Phase == "stalled" && a.n("ui") == 1 && b.node.Phase == "succeeded" && b.n("ui") == 0
}

//lean:ensures result
func C_Output() bool {
	a := job(types.Task{})
	a.port = 1
	a.node.Phase = "stalled"
	n, err := z_buf(a, []byte("abc"))
	b := job(types.Task{})
	b.node.Phase = "running"
	m, err2 := z_buf(b, []byte("ab"))
	c := job(types.Task{})
	c.writeErr = true
	_, err3 := z_buf(c, []byte("ab"))
	return err == nil && n == 3 && a.node.Phase == "running" && a.n("write") == 1 && a.n("send:poison") == 1 && a.n("ui") == 1 && a.n("stall-reset") >= 1 &&
		err2 == nil && m == 2 && b.n("write") == 1 && b.n("stall-reset") >= 1 && b.n("send:poison") == 0 && b.node.Phase == "running" && err3 != nil
}

// The first events are sent before the main loop reads: they must fit.
//
//lean:ensures result
func C_EventCapacity() bool {
	ze := &Env{taskNames: []string{"a", "b", "c", "d"}}
	ze.wf.Tasks.K = []string{"a", "b", "c", "d"}
	ze.wf.Tasks.V = []types.Task{tk("a"), tk("b"), tk("c"), tk("d")}
	err := runStart(ze)
	return err == nil && len(ze.tr) == 4 && ze.capacity >= 4
}

//lean:ensures result
func C_ProcNew() bool {
	return procNew(types.Task{}) == "noop" && procNew(types.Task{Sh: "x"}) == "host" && procNew(types.Task{Command: types.Strings{"x"}}) == "host" && procNew(types.Task{Image: "i", Sh: "x"}) == "container" &&
		procNew(types.Task{Image: "i"}) == "container" && procNew(types.Task{Manifests: types.Strings{"m"}}) == "k8s"
}

//lean:ensures result
func C_HostRun() bool {
	ze := &Env{pid: 7}
	err := hostRun(ze, &host{Task: types.Task{Command: types.Strings{"x", "y"}, Args: types.Strings{"z"}, WorkingDir: "w", Env: types.EnvVars{"A": "t"}}, spec: types.Spec{Env: types.EnvVars{"A": "s"}}})
	e := &Env{pid: 7, startErr: true}
	err2 := hostRun(e, &host{Task: types.Task{Sh: "x"}})
	f := &Env{pid: 7, runErr: true}
	err3 := hostRun(f, &host{Task: types.Task{Sh: "x"}})
	c := ze.cmd
	return err == nil && c.Path == "x" && len(c.Args) == 2 && c.Args[0] == "y" && c.Args[1] == "z" && c.Dir == "w" && c.Setpgid && len(c.Env) == 3 && c.Env[0] == "A=os" && c.Env[1] == "A=s" && c.Env[2] == "A=t" &&
		ze.n("stopper") == 1 && ze.before("start", "stopper") && ze.before("stopper", "wait") && err2 != nil && e.n("wait") == 0 && e.n("stopper") == 0 && err3 != nil && f.cmd.Path == "sh"
}

//lean:ensures result
func C_HostStop() bool {
	ze := &Env{}
	err := hostStop(ze, &host{}, 7)
	return err == nil && ze.n("group") == 1 && ze.before("group", "syscall.SIGTERM") && ze.before("syscall.SIGTERM", "sleep2") && (ze.before("sleep2", "os.Kill") || ze.before("sleep2", "syscall.SIGKILL"))
}

//lean:ensures result
func C_Binds() bool {
	b, err := createBinds(&container{Task: types.Task{VolumeMounts: []types.VolumeMount{{Name: "v", MountPath: "/m"}, {Name: "none", MountPath: "/n"}, {Name: "w", MountPath: "/o"}}},
		spec: types.Spec{Volumes: []types.Volume{{Name: "w", HostPath: types.HostPath{Path: "p"}}, {Name: "v", HostPath: types.HostPath{Path: "q"}}}}})
	return err == nil && len(b) == 2 && b[0] == "/abs/q:/m" && b[1] == "/abs/p:/o"
}

// What another resource needs comes first.
//
//lean:ensures result
func C_SortKinds() bool {
	k := []string{"Deployment", "Service", "ConfigMap", "Namespace", "ServiceAccount", "Ingress", "Secret", "CustomResourceDefinition", "ClusterRole", "ClusterRoleBinding", "StatefulSet"}
	sortKinds(k)
	at := map[string]int{}
	for i, x := range k {
		at[x] = i
	}
	return len(at) == 11 && at["Namespace"] == 0 && at["Secret"] < at["Deployment"] && at["ConfigMap"] < at["Deployment"] && at["ConfigMap"] < at["StatefulSet"] && at["ServiceAccount"] < at["Deployment"] &&
		at["CustomResourceDefinition"] < at["Deployment"] && at["ClusterRole"] < at["ClusterRoleBinding"]
}

func one(p string, pt types.TaskType, x any) int {
	ze := &Env{}
	ze.subgraph.Nodes.set("p", TaskNode{Name: "p", Phase: p, Task: types.Task{Type: pt}})
	ze.subgraph.Nodes.set("a", TaskNode{Name: "a", Phase: "pending"})
	ze.subgraph.Parents.set("a", []string{"p"})
	runEvent(ze, x)
	return ze.n("go")
}

//lean:ensures result
func C_EventOneParent() bool {
	return one("succeeded", "Job", childEvent("a")) == 1 && one("running", "Service", "a") == 1 && one("skipped", "Job", "a") == 1 &&
		one("pending", "Job", childEvent("a")) == 0 && one("pending", "Job", "a") == 0 && one("running", "Job", "a") == 0 && one("failed", "Job", childEvent("a")) == 0 && one("cancelled", "Service", "a") == 0
}

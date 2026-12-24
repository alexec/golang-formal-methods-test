package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const long = "forever"

func scenarios() []*scenario {
	var l []*scenario
	add := func(s scenario) { l = append(l, &s) }
	stopAfter := func(waits ...any) func(d *driver) {
		return func(d *driver) {
			for i := 0; i < len(waits); i += 2 {
				d.wait(waits[i].(string), waits[i+1].(int))
			}
			d.stop()
		}
	}

	// ---- order, closure, exit
	add(scenario{name: "chain", req: "c", tasks: []task{{n: "a", sh: "sleep 0.3"}, {n: "b", d: "a", sh: "sleep 0.3"}, {n: "c", d: "b"}, {n: "z", d: "a"}, {n: "y"}}})
	add(scenario{name: "middle", req: "b", tasks: []task{{n: "a"}, {n: "b", d: "a", sh: "sleep 0.5"}, {n: "c", d: "b"}}})
	add(scenario{name: "two-requests", req: "b c", tasks: []task{{n: "a"}, {n: "b", d: "a"}, {n: "c", sh: "sleep 1.5"}, {n: "x"}}})
	// b ends well after a, see REPORT.md for the narrowing
	add(scenario{name: "diamond", ui: true, req: "d", tasks: []task{{n: "r"}, {n: "a", d: "r"}, {n: "b", d: "r", sh: "await go"}, {n: "d", d: "a b", sh: "sleep 1"}},
		drive: func(d *driver) {
			d.waitPhase("a", "succeeded")
			time.Sleep(700 * time.Millisecond)
			d.touch("go")
		}})
	// a silent service that need not run again does not keep the engine up
	add(scenario{name: "silent-service", req: "a b", tasks: []task{{n: "a", svc: true, policy: "OnFailure", sh: long, extra: obj{"stalledTimeout": "1s"}}, {n: "b", sh: "sleep 3"}}})
	add(scenario{name: "three-parents", req: "d", tasks: []task{{n: "a"}, {n: "b", sh: "sleep 1.2"}, {n: "c", sh: "sleep 2.4"}, {n: "d", d: "a b c", sh: "sleep 0.5"}}})
	add(scenario{name: "parallel", req: "a b c", tasks: []task{{n: "a", sh: "starts 3"}, {n: "b", sh: "starts 3"}, {n: "c", sh: "starts 3"}}})
	// many status changes: without the UI nothing reads them
	fan := scenario{name: "fan-out", seats: map[string]int{"s": 9}, tasks: []task{{n: "r"}}}
	for i := 0; i < 15; i++ {
		n := fmt.Sprintf("t%d", i)
		fan.tasks = append(fan.tasks, task{n: n, d: "r", mutex: n, sem: "s"})
		fan.req += n + " "
	}
	add(fan)
	add(scenario{name: "noop", req: "b", tasks: []task{{n: "a", noproc: true}, {n: "b", d: "a"}}})
	add(scenario{name: "noop-only", req: "a", nostart: true, tasks: []task{{n: "a", noproc: true}}})
	add(scenario{name: "nothing", nostart: true, tasks: []task{{n: "a"}}})

	// ---- failure and restart policy
	add(scenario{name: "fail", req: "b c", tasks: []task{{n: "a", sh: "starts 2", rc: "3"}, {n: "b", d: "a"}, {n: "c", svc: true, sh: long}}})
	add(scenario{name: "fail-dep-running", req: "c", tasks: []task{{n: "a", rc: "1", sh: "sleep 0.3"}, {n: "b", sh: "sleep 60"}, {n: "c", d: "a b"}}})
	add(scenario{name: "retry", req: "b", tasks: []task{{n: "a", policy: "OnFailure", rc: "$((N<3))"}, {n: "b", d: "a"}}})
	add(scenario{name: "retry-stopped", req: "a", tasks: []task{{n: "a", policy: "OnFailure", rc: "1"}},
		drive: func(d *driver) { d.wait("end a", 2); time.Sleep(2 * time.Second); d.stop() }})
	add(scenario{name: "always-job", req: "a b", tasks: []task{{n: "a", policy: "Always"}, {n: "b", policy: "Always", rc: "$((N%2))"}}, drive: stopAfter("start a", 3, "start b", 3)})
	add(scenario{name: "service-restarts", req: "a", tasks: []task{{n: "a", svc: true, rc: "$((N%2))", sh: "sleep 0.2"}}, drive: stopAfter("start a", 3)})
	add(scenario{name: "service-never", req: "a b", tasks: []task{{n: "a", svc: true, policy: "Never", sh: "starts 2", rc: "2"}, {n: "b", svc: true, sh: long}}})
	add(scenario{name: "service-onfailure", req: "a b", tasks: []task{{n: "a", svc: true, policy: "OnFailure", sh: "sleep 0.2", rc: "$((N<2))"}, {n: "b", svc: true, sh: long}},
		drive: func(d *driver) { d.wait("end a", 2); time.Sleep(4 * time.Second); d.stop() }})
	add(scenario{name: "bad-command", req: "b", nostart: true, tasks: []task{{n: "a", noproc: true, broken: true, extra: obj{"command": []string{"/does/not/exist"}}}, {n: "b", d: "a"}},
		after: func(d *driver) { d.val("started", d.count("start b")) }})

	// ---- services
	add(scenario{name: "service-then-job", req: "b", tasks: []task{{n: "a", svc: true, sh: long}, {n: "b", d: "a", sh: "sleep 0.5"}}})
	add(scenario{name: "service-stays", req: "a b", tasks: []task{{n: "a", svc: true, sh: long}, {n: "b", d: "a"}},
		drive: func(d *driver) { d.wait("end b", 1); time.Sleep(2 * time.Second); d.stop() }})
	add(scenario{name: "two-services", req: "c", tasks: []task{{n: "a", svc: true, sh: long}, {n: "b", d: "a", svc: true, sh: long}, {n: "c", d: "b"}}})

	// ---- mutex and semaphore
	hold := func(s string) []task {
		var ts []task
		for _, n := range fields("a b c d") {
			ts = append(ts, task{n: n, sh: s})
		}
		return ts
	}
	with := func(ts []task, f func(i int, t *task)) []task {
		for i := range ts {
			f(i, &ts[i])
		}
		return ts
	}
	add(scenario{name: "mutex", req: "a b c d", tasks: with(hold("sleep 0.4"), func(i int, t *task) { t.mutex = "m" })})
	add(scenario{name: "mutexes", req: "a b", tasks: []task{{n: "a", mutex: "m1", sh: "starts 2"}, {n: "b", mutex: "m2", sh: "starts 2"}}})
	add(scenario{name: "mutex-fail", req: "a b", tasks: []task{{n: "a", mutex: "m", rc: "$((N<2))", policy: "OnFailure"}, {n: "b", mutex: "m", rc: "$((N<2))", policy: "OnFailure"}}})
	add(scenario{name: "mutex-stop", req: "a b c", tasks: []task{{n: "a", mutex: "m", sh: long}, {n: "b", mutex: "m", sh: long}, {n: "c", mutex: "m", sh: long}}, drive: func(d *driver) {
		d.wait("start", 1)
		time.Sleep(500 * time.Millisecond)
		d.stop()
	}})
	add(scenario{name: "semaphore-2", req: "a b c d", seats: map[string]int{"s": 2}, tasks: with(hold("starts 2; sleep 0.4"), func(i int, t *task) { t.sem = "s" })})
	add(scenario{name: "semaphore-1", req: "a b c d", seats: map[string]int{"s": 1, "o": 4}, tasks: with(hold("sleep 0.3"), func(i int, t *task) { t.sem = "s" })})
	add(scenario{name: "semaphore-3", req: "a b c d", seats: map[string]int{"s": 3, "o": 1}, tasks: with(hold("starts 3; sleep 0.4"), func(i int, t *task) { t.sem = "s" })})
	add(scenario{name: "semaphore-fail", req: "a b", seats: map[string]int{"s": 1}, tasks: with(hold("")[:2], func(i int, t *task) { t.sem = "s"; t.rc = "$((N<2))"; t.policy = "OnFailure" })})

	// ---- lifecycle hooks
	hooks := []task{{n: "ok", hook: true, sh: "sleep 0.5"}, {n: "bad", hook: true, sh: "sleep 0.5"}, {n: "gok", hook: true, sh: "sleep 0.5"}, {n: "gbad", hook: true, sh: "sleep 0.5"}}
	hs := func(ts ...task) []task { return append(ts, hooks...) }
	add(scenario{name: "hooks-ok", req: "b", gok: "gok", gbad: "gbad", tasks: hs(task{n: "a", ok: "ok", bad: "bad"}, task{n: "b", d: "a", ok: "ok", bad: "bad"})})
	add(scenario{name: "hooks-fail", req: "a", gok: "gok", gbad: "gbad", tasks: hs(task{n: "a", ok: "ok", bad: "bad", rc: "1"})})
	add(scenario{name: "hooks-retry", req: "a", gok: "gok", gbad: "gbad", tasks: hs(task{n: "a", ok: "ok", bad: "bad", rc: "$((N<2))", policy: "OnFailure"})})
	add(scenario{name: "hooks-stop", req: "a b", gok: "gok", gbad: "gbad", tasks: hs(task{n: "a", ok: "ok", bad: "bad"}, task{n: "b", svc: true, sh: long, ok: "ok", bad: "bad"}),
		drive: func(d *driver) { d.wait("end ok", 1); time.Sleep(500 * time.Millisecond); d.stop() }})
	add(scenario{name: "hook-fails", req: "a", gok: "gok", tasks: []task{{n: "a", ok: "ok"}, {n: "ok", hook: true, rc: "1"}, {n: "gok", hook: true, rc: "1"}}})
	add(scenario{name: "hook-only-bad", req: "a", gbad: "gbad", tasks: hs(task{n: "a", bad: "bad"})})

	add(scenario{name: "hook-missing", req: "a", tasks: []task{{n: "a", extra: obj{"lifecycle": obj{"onSuccess": "ghost"}}}}})

	// ---- present defects, see REPORT.md; run them with CHECK_ONLY=<name>
	defect := func(s scenario) { s.defect = true; add(s) }
	defect(scenario{name: "defect-diamond", req: "d", tasks: append([]task{{n: "a", sh: "sleep 0.7"}, {n: "b", sh: "sleep 0.3", ok: "ok"}, {n: "d", d: "a b", sh: "sleep 2"}}, task{n: "ok", hook: true, sh: "sleep 1.2"})})
	defect(scenario{name: "defect-semaphore-stop", req: "a b", seats: map[string]int{"s": 1}, tasks: []task{{n: "a", sem: "s", sh: long}, {n: "b", sem: "s", sh: long}},
		drive: func(d *driver) { d.wait("start", 1); time.Sleep(500 * time.Millisecond); d.stop() }})
	defect(probeScenario("defect-ready-no-port", "ready", "0 0 1", 1, 0))
	live := probeScenario("defect-live-restart", "live", "1 0 0 1", 0, 2)
	live.req = "a b"
	live.drive = stopAfter("start a", 2)
	defect(live)
	defect(scenario{name: "defect-grace", req: "a", extra: obj{"terminationGracePeriodSeconds": 10}, tasks: []task{{n: "a", svc: true, sh: `trap 'ev term a; exit' TERM; ev term a; forever`}},
		drive: func(d *driver) { d.wait("term a", 1); d.stop() }, after: func(d *driver) { d.val("terms", d.count("term a")) }})

	// ---- skip
	add(scenario{name: "skip-arg", req: "c", skip: []string{"b"}, skipped: "b", tasks: []task{{n: "a"}, {n: "b", d: "a"}, {n: "c", d: "b"}}})
	add(scenario{name: "skip-requested", req: "a", skip: []string{"a"}, skipped: "a", nostart: true, tasks: []task{{n: "a"}}})
	old := func(d *driver, name string, age time.Duration) {
		d.touch(name)
		t := time.Now().Add(-age)
		must(os.Chtimes(filepath.Join(d.dir, name), t, t))
	}
	tw := func(w, t string) obj { return obj{"watch": fields(w), "targets": fields(t)} }
	add(scenario{name: "skip-targets", req: "a b c e f", skipped: "a", tasks: []task{
		{n: "a", extra: tw("src", "new1 new2")}, {n: "b", d: "a", extra: tw("src", "new1 older")}, {n: "c", extra: tw("src", "new1 missing")},
		{n: "e", extra: tw("src newest", "new1 new2")}, {n: "f", extra: obj{"watch": []string{"src"}}}},
		setup: func(d *driver) {
			old(d, "older", 3*time.Hour)
			old(d, "src", 2*time.Hour)
			old(d, "new1", time.Hour)
			old(d, "new2", time.Hour)
			old(d, "newest", time.Minute)
		}})

	// ---- watch
	settle := func() { time.Sleep(1200 * time.Millisecond) }
	add(scenario{name: "watch-service", req: "a b", tasks: []task{{n: "a", svc: true, sh: long, extra: obj{"watch": "src"}}, {n: "b", d: "a"}},
		setup: func(d *driver) { d.touch("src") },
		drive: func(d *driver) {
			for i := 1; i <= 2; i++ {
				d.wait("start a", i)
				d.wait("end b", i)
				settle()
				d.ev("watch", "a", 0)
				d.touch("src")
			}
			d.wait("start a", 3)
			d.wait("end b", 3)
			settle()
			d.stop()
		}})
	add(scenario{name: "watch-dir", req: "a s", tasks: []task{{n: "a", extra: obj{"watch": "dir", "workingDir": "wd"}}, {n: "b", d: "a"}, {n: "c", d: "b"}, {n: "s", svc: true, d: "c", sh: long}},
		setup: func(d *driver) { must(os.MkdirAll("wd/dir/sub", 0o755)) },
		drive: func(d *driver) {
			for i, f := range []string{"wd/dir/new", "wd/dir/sub/new", "wd/dir/sub/new"} {
				d.wait("start s", i+1)
				d.wait("start a", i+1)
				settle()
				d.ev("watch", "a", 0)
				d.touch(f)
			}
			d.wait("start s", 4)
			settle()
			d.stop()
		}})
	add(scenario{name: "watch-new-dir", req: "a s", tasks: []task{{n: "a", extra: obj{"watch": "dir"}}, {n: "s", svc: true, sh: long}},
		setup: func(d *driver) { must(os.MkdirAll("dir", 0o755)) },
		drive: func(d *driver) {
			d.wait("end a", 1)
			settle()
			d.ev("watch", "a", 0)
			must(os.Mkdir("dir/d2", 0o755))
			d.wait("end a", 2)
			settle()
			d.ev("watch", "a", 0)
			d.touch("dir/d2/f")
			d.wait("end a", 3)
			d.stop()
		}})

	// ---- readiness, liveness
	add(portScenario("port-map", "1:%d"))
	add(portScenario("port-plain", "%d"))
	add(probeScenario("ready-http", "ready", "0 1 0 1 1", 2, 9))
	add(probeScenario("ready-default", "ready", "0 0 1", 1, 0))
	add(probeScenario("ready-fail", "ready", "0 0 1 0 0 0", 3, 3))
	add(probeScenario("live-fail", "live", "1 0 1 0 0", 0, 2))

	// ---- processes
	add(scenario{name: "orphans", req: "s", tasks: []task{
		{n: "a", sh: `(trap 'ev term a; exit' TERM; echo > "$KD/trapped"; forever) >/dev/null 2>&1 &
await trapped`},
		{n: "s", svc: true, d: "a", sh: long}},
		drive: stopAfter("term a", 1)})
	// the helper ignores SIGTERM and holds the output open: kit has to kill it
	add(scenario{name: "stubborn", req: "a", tasks: []task{{n: "a", svc: true, sh: `sh -c 'trap "" TERM; echo $$ > "$KD/helper"; while :; do sleep 0.2; done' &
await helper; ` + long}},
		drive: func(d *driver) {
			d.until("helper", func() bool { b, _ := os.ReadFile("helper"); return len(b) > 1 })
			d.stop()
		},
		after: func(d *driver) {
			b, _ := os.ReadFile("helper")
			var p int
			fmt.Sscan(string(b), &p)
			for i := 0; i < 200 && !dead(p); i++ {
				time.Sleep(50 * time.Millisecond)
			}
			d.val("helper-dead", dead(p))
		}})
	add(scenario{name: "grace", req: "a", extra: obj{"terminationGracePeriodSeconds": 20}, tasks: []task{{n: "a", svc: true, sh: `(trap 'sleep 1.5; ev term a; exit' TERM; echo > "$KD/trapped"; forever) &
await trapped; ` + long}},
		drive: func(d *driver) {
			d.until("trap", func() bool { _, err := os.Stat("trapped"); return err == nil })
			d.stop()
		},
		after: func(d *driver) { d.val("terms", d.count("term a")) }})

	// ---- refused workflows
	bad := func(name, req string, skip []string, ts ...task) {
		add(scenario{name: "invalid-" + name, invalid: true, req: req, skip: skip, tasks: ts})
	}
	bad("task", "a nope", nil, task{n: "a"})
	bad("skip", "a", []string{"nope"}, task{n: "a"})
	bad("dep", "a", nil, task{n: "a"}, task{n: "b", d: "nope"})
	bad("cycle", "a", nil, task{n: "a"}, task{n: "b", d: "d"}, task{n: "c", d: "b"}, task{n: "d", d: "c a"})
	bad("self", "a", nil, task{n: "a"}, task{n: "b", d: "b"})
	bad("command-sh", "a", nil, task{n: "a"}, task{n: "b", extra: obj{"command": "true"}})
	bad("manifests-sh", "a", nil, task{n: "a"}, task{n: "b", extra: obj{"manifests": "x"}})
	bad("manifests-image", "a", nil, task{n: "a"}, task{n: "b", noproc: true, extra: obj{"manifests": "x", "image": "y"}})
	bad("manifests-command", "a", nil, task{n: "a"}, task{n: "b", noproc: true, extra: obj{"manifests": "x", "command": "y"}})
	bad("watch", "a", nil, task{n: "a", extra: obj{"watch": "missing"}})

	// ---- values: environment, logs, UI, terminal
	add(envScenario())
	add(scenario{name: "args", req: "a", nostart: true, tasks: []task{{n: "a", noproc: true, extra: obj{"command": []string{"sh", "-c", `. "$KD/ev.sh"; val args "$#:$0:$1:$2"`}, "args": []string{"zero", "o n e", "two"}}}}})
	add(scenario{name: "logs", req: "b", tasks: []task{{n: "a", sh: "echo to-out; echo to-err >&2; printf 'in two'; sleep 0.3; echo ' parts'"}, {n: "b", d: "a", sh: "echo quiet; echo quiet-err >&2", extra: obj{"log": "b.txt"}}},
		setup: func(d *driver) {
			must(os.Mkdir("logs", 0o755))
			must(os.WriteFile("logs/a.log", []byte("stale"), 0o644))
		},
		after: func(d *driver) {
			a, _ := os.ReadFile("logs/a.log")
			b, _ := os.ReadFile("b.txt")
			has := func(s, sub string) bool { return strings.Contains(s, sub) }
			d.val("a", fmt.Sprint(has(string(a), "to-out\n"), has(string(a), "to-err\n"), has(string(a), "in two parts\n"), has(string(a), "stale")))
			d.val("b", fmt.Sprint(has(string(b), "quiet\n"), has(string(b), "quiet-err\n")))
			named := func(s string) bool {
				for _, line := range strings.Split(d.log.String(), "\n") {
					if has(line, s) && has(line, "[a]") {
						return true
					}
				}
				return false
			}
			d.val("log-a", fmt.Sprint(named("to-out"), named("to-err"), named("in two parts")))
			d.val("log-b", has(d.log.String(), "quiet"))
		}})
	add(uiScenario())
	add(stallScenario())
	add(scenario{name: "ui-fail", ui: true, req: "a", tasks: []task{{n: "a", rc: "4", policy: "OnFailure"}, {n: "b", d: "a"}, {n: "c"}},
		drive: func(d *driver) {
			d.waitPhase("a", "failed")
			d.val("a", d.phase("a"))
			d.stop()
		}})
	title := func(name, req string, f func(d *driver), ts ...task) {
		add(scenario{name: "title-" + name, pty: true, req: req, tasks: ts, drive: f, after: func(d *driver) {
			time.Sleep(time.Second)
			b, _ := os.ReadFile("tty")
			t := regexp.MustCompile("\x1b\\]0;kit [^:]*: ([^\x1b\a]*)").FindAllStringSubmatch(string(b), -1)
			last, starting := "none", false
			for _, m := range t {
				last = m[1]
				starting = starting || strings.HasPrefix(last, "starting")
			}
			if name != "ready" { // there the stop comes after the last title
				d.val("last", last)
			}
			d.val("starting", starting)
			d.val("bell", strings.Contains(regexp.MustCompile("\x1b\\]0;[^\x1b\a]*(\x1b\\\\|\a)").ReplaceAllString(string(b), ""), "\a"))
		}})
	}
	title("done", "b", nil, task{n: "a", sh: "sleep 0.5"}, task{n: "b", d: "a"})
	title("failed", "a", nil, task{n: "a", rc: "1", sh: "sleep 0.5"})
	title("ready", "a b", func(d *driver) {
		d.wait("end b", 1)
		d.until("ready", func() bool { b, _ := os.ReadFile("tty"); return strings.Contains(string(b), ": ready") })
		time.Sleep(500 * time.Millisecond)
		b, _ := os.ReadFile("tty")
		d.val("bell-ready", strings.Contains(string(b), "\a"))
		d.stop()
	}, task{n: "a", svc: true, sh: long}, task{n: "b", d: "a", sh: "sleep 0.5"})

	add(scenario{name: "types", after: typeValues})
	dockerScenarios(add)
	k8sScenarios(add)
	return l
}

func portScenario(name, ports string) scenario {
	return scenario{name: name, req: "b", tasks: []task{{n: "a", svc: true, probe: "port", sh: long}, {n: "b", d: "a"}},
		setup: func(d *driver) {
			p := freePort()
			d.extra["a"] = obj{"ports": fmt.Sprintf(ports, p)}
			d.extra["port"] = obj{"p": p}
		},
		drive: func(d *driver) {
			d.wait("start a", 1)
			time.Sleep(7 * time.Second) // more than one probe period
			d.ev("listen", "a", 0)
			l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", d.extra["port"]["p"]))
			must(err)
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}}
}

// probeScenario answers the probes with a fixed list of results; the last one repeats
func probeScenario(name, kind, answers string, nok, nbad int) scenario {
	t := task{n: "a", svc: true, sh: long, nok: nok}
	field, ev := "readinessProbe", "readyq"
	if kind == "live" {
		field, ev, t.nlive, t.nok = "livenessProbe", "liveq", nbad, 0
	} else {
		t.probe, t.nbad = "http", nbad
	}
	// a service without a readiness probe is up at once
	stops := strings.HasSuffix(name, "fail")
	// b is still running when more probes succeed: that must not restart it
	s := scenario{name: name, req: "b", tasks: []task{t, {n: "b", d: "a", sh: "sleep 2.5"}}}
	if stops {
		s.req = "a"
	}
	s.setup = func(d *driver) {
		l, err := net.Listen("tcp", "localhost:0")
		must(err)
		var n atomic.Int32
		as := fields(answers)
		go func() {
			_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(n.Add(1)) - 1
				ok := as[min(i, len(as)-1)] == "1" && r.URL.Path == "/health"
				v := 0
				if ok {
					v = 1
				}
				d.ev(ev, "a", v)
				if !ok {
					w.WriteHeader([]int{500, 404, 503}[i%3])
				}
			}))
		}()
		q := fmt.Sprintf("http://localhost:%d/health?period=1s&initialDelay=2s", l.Addr().(*net.TCPAddr).Port)
		if nok > 1 {
			q += fmt.Sprintf("&successThreshold=%d", nok)
		}
		if nbad > 0 {
			q += fmt.Sprintf("&failureThreshold=%d", nbad)
		}
		d.extra["a"] = obj{field: q}
		if kind == "ready" && name != "defect-ready-no-port" {
			// without a port the engine ignores the probe, see REPORT.md
			d.extra["a"]["ports"] = fmt.Sprint(freePort())
		}
	}
	if stops {
		s.drive = func(d *driver) {
			d.wait("start a", 1)
			d.waitDead("a")
			time.Sleep(2500 * time.Millisecond) // no more probes come
			d.stop()
		}
	}
	return s
}

func envScenario() scenario {
	names := fields("KHOST KHOST2 SPEC SPECFILE BOTH FILETASK TASK TASKFILE EQ")
	sh := ""
	for _, n := range names {
		sh += fmt.Sprintf("val %s \"$%s\"\n", n, n)
	}
	sh += "val wd \"$(basename \"$(pwd)\")\"\n"
	return scenario{name: "env", req: "a", tasks: []task{{n: "a", sh: sh, extra: obj{
		"workingDir": "wd", "envfile": []string{"task.env"},
		"env": []any{"TASK=task", "BOTH=task", "EQ=a=b=c", obj{"name": "FILETASK", "value": "task"}, obj{"name": "KHOST2", "value": "task"}}}}},
		extra: obj{"env": obj{"SPEC": "spec", "BOTH": "spec", "TASKFILE": "spec", "KHOST": "spec"}, "envfile": []string{"spec.env"}},
		setup: func(d *driver) {
			must(os.Mkdir("wd", 0o755))
			must(os.WriteFile("spec.env", []byte("# comment\n\n  SPECFILE=specfile  \nSPEC=specfile\n"), 0o644))
			must(os.WriteFile("wd/task.env", []byte("TASKFILE=taskfile\nFILETASK=taskfile"), 0o644))
		}}
}

func uiScenario() scenario {
	return scenario{name: "ui", ui: true, req: "b c", skip: []string{"c"}, skipped: "c", tasks: []task{
		{n: "a", sh: "echo line-one; await go"}, {n: "b", d: "a", svc: true, sh: "echo hi; forever"}, {n: "c"}},
		drive: func(d *driver) {
			d.waitPhase("a", "running")
			d.waitPhase("c", "skipped")
			d.val("b-pending", d.phase("b"))
			stream := func(path string) *syncBuf {
				buf := &syncBuf{}
				go func() {
					resp, err := http.Get(fmt.Sprintf("http://localhost:%d%s", d.port, path))
					if err != nil {
						return
					}
					defer resp.Body.Close()
					b := make([]byte, 4096)
					for {
						n, err := resp.Body.Read(b)
						_, _ = buf.Write(b[:n])
						if err != nil {
							return
						}
					}
				}()
				return buf
			}
			evs, logs := stream("/events"), stream("/logs/a")
			has := func(b *syncBuf, parts ...string) func() bool {
				return func() bool {
				next:
					for _, line := range strings.Split(b.String(), "\n") {
						for _, p := range parts {
							if !strings.Contains(line, p) {
								continue next
							}
						}
						return true
					}
					return false
				}
			}
			d.until("first events", has(evs, "data:", `"name":"b"`, `"phase":"pending"`))
			d.until("first events", has(evs, "data:", `"name":"a"`, `"phase":"running"`))
			d.until("log", has(logs, "data: line-one"))
			d.touch("go")
			d.until("event a", has(evs, "data:", `"name":"a"`, `"phase":"succeeded"`))
			d.until("event b", has(evs, "data:", `"name":"b"`, `"phase":"running"`))
			d.val("phases", d.phase("a")+" "+d.phase("b")+" "+d.phase("c"))
			_, g := d.get("/dag")
			d.val("edges", strings.Contains(g, `"children":{"a":["b"]}`) && strings.Contains(g, `"parents":{"b":["a"]}`))
			code, page := d.get("/")
			d.val("page", fmt.Sprint(code, strings.Contains(strings.ToLower(page), "<html")))
			code, _ = d.get("/logs/nope")
			d.val("no-log", code)
			d.stop()
		}}
}

// a silent service becomes "stalled", still lets its children run, and
// recovers when it writes output
func stallScenario() scenario {
	return scenario{name: "stall", ui: true, req: "a c p", setup: func(d *driver) { d.extra["p"] = obj{"ports": fmt.Sprint(freePort())} }, tasks: []task{
		{n: "a", svc: true, sh: "await go; while :; do echo x; sleep 0.2; done", extra: obj{"stalledTimeout": "4s"}},
		{n: "b", sh: "await go2", extra: obj{"stalledTimeout": "4s"}},
		{n: "c", d: "a b", svc: true, sh: long},
		{n: "p", svc: true, probe: "port", sh: "await go; while :; do echo x; sleep 0.2; done", extra: obj{"stalledTimeout": "4s"}}},
		drive: func(d *driver) {
			d.waitPhase("a", "running")
			d.waitPhase("a", "stalled")
			d.waitPhase("p", "stalled")
			d.touch("go2")
			d.wait("start c", 1)
			d.val("up", d.phase("c"))
			d.touch("go")
			d.waitPhase("a", "running")
			d.waitPhase("p", "starting") // its port never opens
			// a task that writes output does not stall, a finished one neither
			quiet := 0
			for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if d.phase("a") == "stalled" {
					quiet++
				}
			}
			d.val("a-stalls", quiet)
			d.val("a", d.phase("a"))
			d.val("b", d.phase("b"))
			d.stop()
		}}
}

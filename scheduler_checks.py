"""Held-out scheduler calibration. Run from the coordinator, outside all audit jobs."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile

import bench

COMMON = r'''package internal
import (
    "context"
    "io"
    "log"
    "testing"
    "time"
    "github.com/kitproj/kit/internal/types"
)
var logger = log.New(io.Discard, "", 0)
func run(t *testing.T, tasks map[string]types.Task, names, skip []string) {
    t.Helper()
    ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
    defer cancel()
    err := RunSubgraph(ctx, cancel, 0, false, logger, &types.Workflow{Tasks:tasks}, names, skip)
    if err != nil || ctx.Err() == context.DeadlineExceeded { t.Fatalf("unexpected exit %v %v",err,ctx.Err()) }
}
'''

DIAMOND = r'''
var ready = make(chan bool, 2)
var release = make(chan bool)
var dispatched int
var successes int
func TestReplay(t *testing.T) {
    parent := types.Task{Sh:"sleep 0.04",RestartPolicy:"Never"}
    run(t, map[string]types.Task{
        "a":parent, "b":parent,
        "c":{Dependencies:types.Strings{"a","b"}, Sh:"sleep 0.04",RestartPolicy:"Never"},
        "keepalive":{Sh:"sleep 1",RestartPolicy:"Never"},
    }, []string{"c","keepalive"}, nil)
    if dispatched != 2 || successes < 1 || successes > 2 { t.Fatalf("bad schedule %d %d",dispatched,successes) }
    t.Logf("B1 child successes=%d",successes)
}
'''

CHANNEL = r'''
func TestReplay(t *testing.T) {
    tasks := map[string]types.Task{}
    names := []string{}
    for i:=0;i<110;i++ {
        name := fmt.Sprintf("job%d",i)
        tasks[name] = types.Task{Sh:"true",RestartPolicy:"Never"}
        names = append(names,name)
    }
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()
    done := make(chan error,1)
    go func(){ done <- RunSubgraph(ctx,cancel,0,false,logger,&types.Workflow{Tasks:tasks},names,names) }()
    select {
    case err := <-done:
        if err != nil { t.Fatal(err) }
        t.Log("B3 completed")
    case <-time.After(3*time.Second):
        stack := make([]byte,4<<20)
        n := runtime.Stack(stack,true)
        blocked := 0
        for _,g := range strings.Split(string(stack[:n]),"\n\n") {
            if strings.Contains(g,"[chan send]") && strings.Contains(g,"/run.go:LINE ") { blocked++ }
        }
        cancel()
        if err := <-done; err != nil { t.Fatal(err) }
        if blocked == 0 { t.Fatal("timeout without evidence of a blocked status send") }
        t.Logf("B3 blocked status senders=%d",blocked)
    }
}
'''

HOOK = r'''
func TestReplay(t *testing.T) {
    marker := t.TempDir()+"/finished"
    run(t,map[string]types.Task{
        "job":{Sh:"sleep 0.05",RestartPolicy:"Never",Lifecycle:&types.Lifecycle{OnSuccess:"notify"}},
        "notify":{Sh:"sleep 0.3 && touch "+marker},
    },[]string{"job"},nil)
    _, err := os.Stat(marker)
    if err != nil && !os.IsNotExist(err) { t.Fatal(err) }
    t.Logf("B5 hook completed=%t",err==nil)
}
'''


def once(text, before, after):
    if text.count(before) != 1:
        raise ValueError("Unexpected Kit source at " + before)
    return text.replace(before, after)


def replay(source, bug):
    if bug == "B1":
        # Pause each parent after success until both have succeeded. Hold the
        # child before its mutex until the loop processed both child events.
        source = once(source, 'setNodeStatus(node, "succeeded", "")', '''
            setNodeStatus(node, "succeeded", "")
            if node.Name=="a" || node.Name=="b" {
                ready <- true
                for len(ready)<2 { time.Sleep(time.Millisecond) }
            }
            if node.Name=="c" { successes++ }
        ''')
        source = once(source, "node.mu.Lock()", 'if node.Name=="c" { <-release }; node.mu.Lock()')
        source = once(source, "blocked := false", 'if taskName=="c" { dispatched++ }; blocked := false')
        anchor = "\n\tfor {\n\t\tselect {\n\t\tcase <-ctx.Done():"
        source = once(source, anchor, """
    released := false
    for {
        if dispatched==2 && !released { close(release); released=true }
        select {
        case <-ctx.Done():""")
        return source, COMMON + DIAMOND
    if bug == "B2":
        # Extract the exact timer callback. Replay completion between the
        # read and write if split, or before the atomic operation otherwise.
        body = source.split("time.AfterFunc(stalledTime, func() {", 1)[1].split("\n\t\t})", 1)[0]
        before = 'taskNode.setStatus("stalled",' if 'taskNode.setStatus("stalled",' in body else 'if message, ok := taskNode.markStalled'
        body = once(body, before, 'taskNode.setStatus("succeeded", ""); '+before)
        imports = COMMON.replace('import (', 'import ("fmt";') if 'fmt.' in body else COMMON
        return source, imports + '''
func TestReplay(t *testing.T) {
    taskNode := &TaskNode{Phase:"running"}
    stalledTime := time.Second
    statusEvents := make(chan *TaskNode,1)
    sendStatus := func(n *TaskNode){ statusEvents <- n }
    _ = sendStatus
''' + body + '''
    t.Logf("B2 final phase=%s",taskNode.getPhase())
}
'''
    if bug == "B3":
        line = next(i for i, s in enumerate(source.splitlines(), 1) if s.strip() == "statusEvents <- node")
        return source, COMMON.replace('import (','import ("fmt";"runtime";"strings";') + CHANNEL.replace("LINE",str(line))
    return source, COMMON.replace('import (','import ("os";') + HOOK


def check(repo, case, bug, expected):
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        for name, content in bench.snapshot(repo, bench.CASES[case][0]).items():
            dest = root / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)
        path = root / "internal/run.go"
        src, test = replay(path.read_text(), bug)
        path.write_text(src)
        (root / "internal/replay_test.go").write_text(test)
        env = dict(os.environ, GOPROXY="off", GOWORK="off", PWD=tmp)
        run = subprocess.run(["go","test","-v","-timeout=20s","-count=1","./internal"],
                             cwd=root, env=env, capture_output=True, text=True)
        if run.returncode or expected not in run.stdout:
            raise RuntimeError(case+" "+bug+"\n"+run.stdout+run.stderr)
        print(case, next(line.split(": ",1)[-1] for line in run.stdout.splitlines() if expected in line), flush=True)


if __name__ == "__main__":
    for bug, before, after in [
        ("B1","B1 child successes=2","B1 child successes=1"),
        ("B2","B2 final phase=stalled","B2 final phase=succeeded"),
        ("B3","B3 blocked status senders=","B3 completed"),
        ("B5","B5 hook completed=false","B5 hook completed=true"),
    ]:
        pair = "hooks" if bug == "B5" else "core"
        check(sys.argv[1], pair, bug, before)
        check(sys.argv[1], pair+"_control", bug, after)

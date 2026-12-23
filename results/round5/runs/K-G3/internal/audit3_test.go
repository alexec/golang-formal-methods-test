package internal

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// child of an Always job: [restart event, child event] race
func TestAuditAlwaysJobChildStarved(t *testing.T) {
	tmp(t)
	const n = 40 // 100 engines exceed fs.inotify.max_user_instances
	var es []*engine
	for i := range n {
		es = append(es, start(t, fmt.Sprintf(`{tasks: {a%d: {sh: "sleep 0.2", restartPolicy: Always}, c%d: {sh: "echo c%d >> trace", dependencies: [a%d]}}}`, i, i, i, i), fmt.Sprint("c", i)))
	}
	time.Sleep(5 * time.Second) // a succeeds at 0.2s, child queued at 3.2s
	if got := len(lines("trace")); got != n {
		t.Errorf("%d of %d children had not run 4.8s after the parent first succeeded", n-got, n)
	}
	blocked := 0
	for i, e := range es {
		if strings.Contains(e.out.String(), fmt.Sprintf(`task "c%d" is blocked by`, i)) {
			blocked++
		}
		if i == 0 || blocked == 1 {
			t.Logf("sample %d:\n%s", i, e.out.String())
		}
		e.out = &syncBuf{} // keep the log short
	}
	t.Logf("%d of %d engines logged the child as blocked by its own parent", blocked, n)
}

func TestAuditNestedNewDir(t *testing.T) {
	watchDir(t)
	e := start(t, `{tasks: {w: {type: Service, sh: "echo w >> trace; sleep 60", watch: [src]}}}`, "w")
	e.wait(time.Second)
	os.MkdirAll("src/x/y/z", 0755)
	e.wait(time.Second)
	n := count("trace", "w")
	write(t, "src/x/y/z/f", "1")
	e.wait(1500 * time.Millisecond)
	if m := count("trace", "w"); m == n {
		t.Errorf("write to src/x/y/z/f ignored (starts before=%d after=%d)", n, m)
	}
}

func TestAuditLogLongLine(t *testing.T) {
	tmp(t)
	p, _, _ := serve(t, 1)
	write(t, "t0.log", "first\n"+strings.Repeat("x", 70000)+"\nlast\n")
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://localhost:%d/logs/t0", p))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "data: last") {
		t.Errorf("log after a 70000-byte line is not shown: %.80q", b)
	}
}

// 130 no-op tasks, none of them with watch
func TestAuditManyTasksNoWatch(t *testing.T) {
	tmp(t)
	var y strings.Builder
	var names []string
	y.WriteString("tasks:\n")
	for i := range 130 {
		fmt.Fprintf(&y, "  t%d: {}\n", i)
		names = append(names, fmt.Sprint("t", i))
	}
	e := start(t, y.String(), names...)
	if err, ok := e.wait(10 * time.Second); err != nil || !ok {
		t.Errorf("finished=%v err=%v", ok, err)
	}
}

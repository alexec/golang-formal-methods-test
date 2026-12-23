//dir: internal

package internal

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func c32Port(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// A client that was slow for a while must still learn the final phase.
func TestC32SlowClientSeesFinalPhase(t *testing.T) {
	port := c32Port(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	node := &TaskNode{Name: "a", Phase: "pending", mu: &sync.Mutex{}, cancel: func() {},
		Task: types.Task{Env: types.EnvVars{"BIG": strings.Repeat("x", 256*1024)}}}
	dag := NewDAG[*TaskNode]("c32")
	dag.AddNode("a", node)
	events := make(chan *TaskNode)
	go StartServer(ctx, port, &sync.WaitGroup{}, dag, events)

	var conn net.Conn
	var err error
	for i := 0; i < 200; i++ {
		if conn, err = net.Dial("tcp", fmt.Sprintf("localhost:%d", port)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /events HTTP/1.0\r\n\r\n")
	r := bufio.NewReaderSize(conn, 1<<20)
	phaseOf := func() (string, error) {
		for {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			line, err := r.ReadString('\n')
			if err != nil {
				return "", err
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				var x struct{ Phase string }
				if err := json.Unmarshal([]byte(data), &x); err != nil {
					return "", err
				}
				return x.Phase, nil
			}
		}
	}
	if _, err := phaseOf(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	// the client does not read now
	for i := 0; i < 400; i++ {
		node.setStatus([]string{"stalled", "running"}[i%2], fmt.Sprint(i))
		events <- node
	}
	node.setStatus("failed", "exit status 1")
	events <- node
	time.Sleep(200 * time.Millisecond) // let the server handle the last event
	last := ""
	for {
		phase, err := phaseOf()
		if err != nil {
			t.Fatalf("last phase the client saw is %q, want failed", last)
		}
		if last = phase; phase == "failed" {
			return
		}
	}
}

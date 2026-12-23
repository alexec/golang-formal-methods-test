//dir: internal

package internal

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func c35Port(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// kit must exit although a client of the UI has stopped reading its stream.
func TestC35ExitsWithClientThatDoesNotRead(t *testing.T) {
	t.Chdir(t.TempDir())
	port := c35Port(t)
	grace := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &grace, Tasks: types.Tasks{
		"a": {Sh: "sleep 60", Type: types.TaskTypeService},
		"b": {Default: true, Targets: types.Strings{strings.Repeat("x", 32<<20)}, Type: types.TaskTypeJob, RestartPolicy: "Always"},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, port, false, log.New(io.Discard, "", 0), wf, []string{"a", "b"}, nil)
	}()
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
	fmt.Fprintf(conn, "GET /events HTTP/1.1\r\nHost: localhost\r\n\r\n")
	time.Sleep(700 * time.Millisecond) // the server fills the socket buffers
	cancel()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("kit does not exit")
	}
}

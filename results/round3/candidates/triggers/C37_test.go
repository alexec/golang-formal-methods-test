//dir: internal

package internal

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func c37Port(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// An open log view must show the output of a re-run.
func TestC37OpenLogViewFollowsRerun(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("src", nil, 0644); err != nil {
		t.Fatal(err)
	}
	port := c37Port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "if [ -s src ]; then seq 1000 1300; echo second-run-end; else echo first-run; fi; exec sleep 60",
			Type: types.TaskTypeService, Watch: types.Strings{"src"}},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, port, false, log.New(io.Discard, "", 0), wf, []string{"a"}, nil)
	}()
	defer func() { cancel(); <-done }()
	for {
		if data, _ := os.ReadFile("logs/a.log"); strings.Contains(string(data), "first-run") {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("first run did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://localhost:%d/logs/a", port), nil)
	var resp *http.Response
	var err error
	for i := 0; i < 100; i++ {
		if resp, err = http.DefaultClient.Do(req); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "first-run") {
			if err := os.WriteFile("src", []byte("x"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if strings.Contains(scanner.Text(), "second-run-end") {
			return
		}
	}
	t.Fatal("the open log view never shows the output of the second run")
}

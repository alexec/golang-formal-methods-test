package internal

import (
	"bytes"
	"context"
	"log"
	"net"
	"os"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func TestAdjudicationEmptyPortsServiceDoesNotReleaseDependent(t *testing.T) {
	dir := t.TempDir()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })

	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Type:    types.TaskTypeService,
			Ports:   types.Ports{},
			Command: types.Strings{"sh", "-c", "sleep 2"},
		},
		"child": {
			Command:      types.Strings{"sh", "-c", "echo child-ran > child-ran"},
			Dependencies: types.Strings{"svc"},
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	var output bytes.Buffer
	_ = RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, []string{"child"}, nil)
	if _, err := os.Stat("child-ran"); !os.IsNotExist(err) {
		t.Fatalf("dependent ran despite its empty-port service being active; stat error = %v; log:\n%s", err, output.String())
	}
	if !bytes.Contains(output.Bytes(), []byte("service starting")) {
		t.Fatalf("service was not left in starting path; log:\n%s", output.String())
	}
}

func TestAdjudicationRunningAnnouncementUsesRawHostPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("the sandbox forbids local TCP listeners, which this end-to-end scheduler trigger requires: %v", err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)

	dir := t.TempDir()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })

	wf := &types.Workflow{Tasks: types.Tasks{
		"web": {
			Type:    types.TaskTypeService,
			Ports:   types.Ports{{ContainerPort: port}},
			Command: types.Strings{"sh", "-c", "sleep 5"},
			ReadinessProbe: &types.Probe{
				TCPSocket:     &types.TCPSocketAction{Port: port},
				PeriodSeconds: 1,
			},
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	var output bytes.Buffer
	_ = RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, []string{"web"}, nil)
	if !bytes.Contains(output.Bytes(), []byte("http://localhost:0")) {
		t.Fatalf("running announcement did not contain raw zero host port; log:\n%s", output.String())
	}
}

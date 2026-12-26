package perchline

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDrainStderr covers the line-by-line logging of a container's stderr.
func TestDrainStderr(t *testing.T) {
	var got []string
	drainStderr(strings.NewReader("first line\n\n   \nsecond line\n"), "run-42", func(format string, args ...any) {
		got = append(got, fmt.Sprintf(format, args...))
	})
	if len(got) != 2 {
		t.Fatalf("logged %d lines, want 2: %v", len(got), got)
	}
	want := []string{
		"run run-42 (container stderr): first line",
		"run run-42 (container stderr): second line",
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("line %d = %q, want %q", i, got[i], w)
		}
	}
}

// TestDockerLauncherLogsContainerStderr drives the real launcher against a
// fake "docker" binary and asserts the container's stderr reaches the log.
func TestDockerLauncherLogsContainerStderr(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fake-docker")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"create\" ]; then\n" +
		"  echo fake-container-42\n" +
		"  exit 0\n" +
		"fi\n" +
		"cat >/dev/null\n" +
		"echo '{\"kind\":\"finish\",\"run\":{\"id\":\"run-42\",\"operator_id\":\"operator\",\"trigger\":\"http\",\"status\":\"ok\"}}'\n" +
		"echo 'the real pi error' >&2\n" +
		"exit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	lines := make(chan string, 16)
	orig := logfErr
	logfErr = func(format string, args ...any) { lines <- fmt.Sprintf(format, args...) }
	t.Cleanup(func() { logfErr = orig })

	la := newDockerLauncher(bin)
	res, err := la.Launch(context.Background(), RunSpec{Run: &Run{ID: "run-42"}}, ContainerConfig{Image: "whatever"})
	if err != nil {
		t.Fatal(err)
	}
	stdout, closeFn := res.Stdout, res.Close
	if res.ContainerID != "fake-container-42" {
		t.Fatalf("container id = %q, want fake-container-42", res.ContainerID)
	}
	// Read the stream to EOF so the process is reaped and the drain goroutine
	// sees the stderr EOF.
	if _, err := io.ReadAll(stdout); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	_ = closeFn()

	deadline := time.Now().Add(2 * time.Second)
	var logged []string
	for time.Now().Before(deadline) {
		select {
		case line := <-lines:
			logged = append(logged, line)
			if strings.Contains(line, "the real pi error") {
				return
			}
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	t.Fatalf("container stderr was not logged: %v", logged)
}

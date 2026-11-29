package doctor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// TestRun is the outcome of running the project's tests for score
// --with-tests. The static score says the hygiene is in place; this says
// whether the code currently passes its own tests.
type TestRun struct {
	Command        string   `json:"command"`
	Passed         bool     `json:"passed"`
	Packages       int      `json:"packages"`
	FailedPackages []string `json:"failed_packages,omitempty"`
	Error          string   `json:"error,omitempty"`
	DurationMS     int64    `json:"duration_ms"`
}

// RunTests runs go test -json ./... (with -tags integration when asked) and
// summarizes it per package. A build failure counts as a failed package.
func RunTests(root string, integration bool, timeout time.Duration) TestRun {
	args := []string{"test", "-json", "-count=1"}
	if integration {
		args = append(args, "-tags", "integration")
	}
	args = append(args, "./...")
	run := TestRun{Command: "go " + strings.Join(args, " ")}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	// Test binaries are grandchildren; without WaitDelay they can hold the
	// pipes open and outlive the timeout.
	cmd.WaitDelay = 5 * time.Second
	stderr := &limitedBuffer{limit: 64 * 1024}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		run.Error = err.Error()
		return run
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		run.Error = err.Error()
		return run
	}
	// Stream the JSON events instead of buffering them: a chatty suite must
	// not exhaust memory. Non-JSON lines (build errors) keep a short tail.
	results := map[string]string{}
	other := &limitedBuffer{limit: 64 * 1024}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var event struct {
			Action  string
			Package string
			Test    string
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			other.Write(append(scanner.Bytes(), '\n'))
			continue
		}
		if event.Test != "" || event.Package == "" {
			continue
		}
		switch event.Action {
		case "pass", "fail", "skip":
			results[event.Package] = event.Action
		}
	}
	_, _ = io.Copy(io.Discard, stdout)
	err = cmd.Wait()
	run.DurationMS = time.Since(start).Milliseconds()

	for pkg, action := range results {
		if action == "fail" {
			run.FailedPackages = append(run.FailedPackages, pkg)
		}
	}
	sort.Strings(run.FailedPackages)
	run.Packages = len(results)
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		run.Error = "timed out after " + timeout.String()
	case err != nil && len(run.FailedPackages) == 0:
		// Build or setup failure before any package reported.
		run.Error = firstLines(stderr.String()+other.String(), 8)
		if run.Error == "" {
			run.Error = err.Error()
		}
	}
	run.Passed = err == nil && run.Error == "" && len(run.FailedPackages) == 0
	return run
}

// limitedBuffer keeps at most limit bytes and silently drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}

func firstLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "\n")
}

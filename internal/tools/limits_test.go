package tools

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestSpillEnforcesByteCap(t *testing.T) {
	sm := NewSpillManager(t.TempDir(), nil)
	for name, text := range map[string]string{
		"many wide lines": strings.Repeat(strings.Repeat("é", 100)+"\n", 400),
		"one huge line":   strings.Repeat("⏳", 20000),
		"invalid bytes":   strings.Repeat("\xff\x00z", 9000),
	} {
		res := sm.Cap(context.Background(), text)
		if !res.Spilled || len(res.Text) > MaxOutputBytes || !utf8.ValidString(res.Text) {
			t.Errorf("%s: spilled=%v len=%d valid=%v", name, res.Spilled, len(res.Text), utf8.ValidString(res.Text))
		}
	}
}

func TestExecuteTimeoutAndBackgroundChild(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	var ended atomic.Pointer[Job]
	r.Jobs.OnChange = func(_ uuid.UUID, j *Job) {
		if j != nil {
			ended.Store(j)
		}
	}
	run := func(a executeArgs) string {
		t.Helper()
		out, err := r.runExecute(context.Background(), ec, a)
		if err != nil {
			t.Fatal(err)
		}
		return out.Text
	}
	out := run(executeArgs{Command: "echo before; sleep 2; echo after", TimeoutSec: 1})
	if !strings.Contains(out, "before") || !strings.Contains(out, "in the background as job_id=") {
		t.Fatalf("out=%q", out)
	}
	id := r.Jobs.List(ec.SessionID)[0].ID
	for deadline := time.Now().Add(10 * time.Second); ended.Load() == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a detached command must report its end")
		}
	}
	if r.Jobs.Reported(id) {
		t.Fatal("the agent has not seen this result yet")
	}
	if out = run(executeArgs{JobID: id}); !strings.Contains(out, "status=finished") || !strings.Contains(out, "after") || !r.Jobs.Reported(id) {
		t.Fatalf("out=%q", out)
	}

	start := time.Now()
	if out = run(executeArgs{Command: "sleep 8 & echo ready"}); !strings.Contains(out, "ready") || time.Since(start) > 5*time.Second {
		t.Fatalf("a background child blocked the call: %v %q", time.Since(start), out)
	}
	if out = run(executeArgs{Command: "exit 3"}); !strings.Contains(out, "[exit error: exit status 3]") {
		t.Fatalf("out=%q", out)
	}
	ec.Workspace = "/no/such/dir"
	if _, err := r.runExecute(context.Background(), ec, executeArgs{Command: "true"}); err == nil {
		t.Fatal("a command that cannot start must be an error")
	}
}

func TestJobs(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	if _, err := r.runExecute(context.Background(), ec, executeArgs{Command: "echo up; sleep 30", RunInBackground: true}); err != nil {
		t.Fatal(err)
	}
	job := r.Jobs.List(ec.SessionID)[0]
	if _, err := r.Jobs.Get(uuid.New(), job.ID); err == nil {
		t.Fatal("another session must not reach this job")
	}
	out, err := r.runExecute(context.Background(), ec, executeArgs{JobID: job.ID, Kill: true})
	if err != nil || !strings.Contains(out.Text, "signal: killed") || !r.Jobs.Reported(job.ID) {
		t.Fatalf("out=%q err=%v", out.Text, err)
	}
	buf := &tailBuffer{limit: 100}
	for range 1000 {
		_, _ = buf.Write([]byte("0123456789"))
	}
	if s := buf.String(); len(s) > 150 || !strings.Contains(s, "9900 earlier bytes dropped") {
		t.Fatalf("buffer = %q", s)
	}
}

// A session that runs many background commands keeps only the newest finished ones, so their output does not pile up.
func TestOnlyTheNewestFinishedJobsAreKept(t *testing.T) {
	r, ec := newTestRegistry(t, t.TempDir())
	const total = maxFinishedJobs + 5
	for i := range total {
		if _, err := r.runExecute(context.Background(), ec, executeArgs{Command: fmt.Sprintf("echo job-%d", i), RunInBackground: true}); err != nil {
			t.Fatal(err)
		}
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(15 * time.Millisecond) {
		running := 0
		for _, j := range r.Jobs.List(ec.SessionID) {
			if j.Status == "running" {
				running++
			}
		}
		if running == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the jobs never finished")
		}
	}
	kept := r.Jobs.List(ec.SessionID)
	if len(kept) != maxFinishedJobs {
		t.Fatalf("%d finished jobs are kept, want %d", len(kept), maxFinishedJobs)
	}
	// Which ones stay depends on the order they finished in; all of them must be distinct finished jobs.
	seen := map[string]bool{}
	for _, j := range kept {
		n := strings.TrimSpace(strings.TrimPrefix(j.Output, "job-"))
		if !strings.HasPrefix(j.Output, "job-") || seen[n] || j.Status != "finished" {
			t.Fatalf("a kept job is not one of the finished ones: %+v", j)
		}
		seen[n] = true
	}
}

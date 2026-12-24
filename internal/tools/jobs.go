package tools

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const (
	maxCommandOutput = 8 << 20
	maxJobOutput     = 256 << 10
)

// tailBuffer keeps the last limit bytes written to it, so a runaway command cannot exhaust memory.
type tailBuffer struct {
	mu      sync.Mutex
	data    []byte
	dropped int
	limit   int
	onWrite func(string)
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.data = append(b.data, p...)
	// Trimming only past twice the limit keeps the copying amortized.
	if len(b.data) > 2*b.limit {
		b.trimLocked()
	}
	b.mu.Unlock()
	if b.onWrite != nil {
		b.onWrite(string(p))
	}
	return len(p), nil
}

func (b *tailBuffer) trimLocked() {
	if cut := len(b.data) - b.limit; cut > 0 {
		b.dropped += cut
		b.data = append([]byte(nil), b.data[cut:]...)
	}
}

func (b *tailBuffer) setLimit(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.limit = n
	b.trimLocked()
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trimLocked()
	if b.dropped > 0 {
		return fmt.Sprintf("[%d earlier bytes dropped]\n%s", b.dropped, b.data)
	}
	return string(b.data)
}

// Job is one shell command. The agent waits for it in the foreground until it is moved to the background.
type Job struct {
	ID        string
	SessionID uuid.UUID
	Command   string
	Started   time.Time

	pid        int
	output     *tailBuffer
	background atomic.Bool
	// reported is set once the agent has seen the result, so it is not told again.
	reported atomic.Bool

	// The fields below are written before done is closed.
	done     chan struct{}
	finished time.Time
	err      error
}

// JobInfo describes a background job to people.
type JobInfo struct {
	ID         string     `json:"id"`
	Command    string     `json:"command"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Output     string     `json:"output"`
}

func (j *Job) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

// Status is "running", or how the command ended.
func (j *Job) Status() string {
	if j.running() {
		return "running"
	}
	if j.err == nil {
		return "finished"
	}
	return "failed: " + j.err.Error()
}

// text returns the output with a note on anything but a clean exit.
func (j *Job) text() string {
	out := j.output.String()
	if j.running() || j.err == nil {
		return out
	}
	if errors.Is(j.err, exec.ErrWaitDelay) {
		return out + "\n[A background process is still attached; use run_in_background for long-running commands.]"
	}
	return fmt.Sprintf("%s\n[exit error: %v]", out, j.err)
}

// Tail returns the last n bytes of output.
func (j *Job) Tail(n int) string { return tail(j.output.String(), n) }

func (j *Job) kill() {
	if j.running() {
		_ = syscall.Kill(-j.pid, syscall.SIGKILL)
	}
}

type JobManager struct {
	// OnChange is called when a session's background jobs start or end; ended is nil for a start.
	OnChange func(sessionID uuid.UUID, ended *Job)

	mu     sync.Mutex
	jobs   map[string]*Job
	closed bool
}

func NewJobManager() *JobManager {
	return &JobManager{jobs: make(map[string]*Job)}
}

// Start runs a command in its own process group.
func (jm *JobManager) Start(sessionID uuid.UUID, dir, command string, onOutput func(string)) (*Job, error) {
	cmd := exec.Command("bash", "-lc", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// A process left behind with "&" keeps the output pipe open; do not wait for it once the command itself exits.
	cmd.WaitDelay = time.Second
	job := &Job{ID: uuid.NewString()[:8], SessionID: sessionID, Command: command, Started: time.Now(), done: make(chan struct{})}
	job.output = &tailBuffer{limit: maxCommandOutput, onWrite: func(s string) {
		if onOutput != nil && !job.background.Load() {
			onOutput(s)
		}
	}}
	cmd.Stdout, cmd.Stderr = job.output, job.output
	// Held across the start, so KillAll never misses a command.
	jm.mu.Lock()
	if jm.closed {
		jm.mu.Unlock()
		return nil, errors.New("the server is shutting down")
	}
	if err := cmd.Start(); err != nil {
		jm.mu.Unlock()
		return nil, err
	}
	job.pid = cmd.Process.Pid
	jm.jobs[job.ID] = job
	jm.mu.Unlock()

	go func() {
		job.err = cmd.Wait()
		job.finished = time.Now()
		close(job.done)
		jm.mu.Lock()
		background, closed := job.background.Load(), jm.closed
		if !background {
			delete(jm.jobs, job.ID)
		}
		jm.mu.Unlock()
		if background {
			job.output.setLimit(maxJobOutput)
			if !closed {
				jm.changed(job.SessionID, job)
			}
		}
	}()
	return job, nil
}

func (jm *JobManager) changed(sessionID uuid.UUID, ended *Job) {
	if jm.OnChange != nil {
		jm.OnChange(sessionID, ended)
	}
}

// Detach moves a job to the background. It reports false if the job has already ended.
func (jm *JobManager) Detach(job *Job) bool {
	jm.mu.Lock()
	if !job.running() {
		jm.mu.Unlock()
		return false
	}
	job.background.Store(true)
	jm.mu.Unlock()
	jm.changed(job.SessionID, nil)
	return true
}

// Get returns a background job of the given session.
func (jm *JobManager) Get(sessionID uuid.UUID, id string) (*Job, error) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	job, ok := jm.jobs[id]
	if !ok || job.SessionID != sessionID {
		return nil, fmt.Errorf("unknown job_id %q; jobs end when the server restarts", id)
	}
	return job, nil
}

// Reported reports whether the agent has already seen how a job ended.
func (jm *JobManager) Reported(id string) bool {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	job, ok := jm.jobs[id]
	return !ok || job.reported.Load()
}

// MarkReported records that the agent has been told how a job ended.
func (jm *JobManager) MarkReported(id string) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	if job, ok := jm.jobs[id]; ok {
		job.reported.Store(true)
	}
}

// List describes a session's background jobs, oldest first, with the end of their output.
func (jm *JobManager) List(sessionID uuid.UUID) []JobInfo {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	out := []JobInfo{}
	for _, job := range jm.jobs {
		if job.SessionID != sessionID || !job.background.Load() {
			continue
		}
		info := JobInfo{ID: job.ID, Command: job.Command, Status: job.Status(), StartedAt: job.Started, Output: job.Tail(4000)}
		if !job.running() {
			info.FinishedAt = &job.finished
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b JobInfo) int { return a.StartedAt.Compare(b.StartedAt) })
	return out
}

// Kill stops one background job without waking the agent about it.
func (jm *JobManager) Kill(sessionID uuid.UUID, id string) error {
	job, err := jm.Get(sessionID, id)
	if err != nil {
		return err
	}
	job.reported.Store(true)
	job.kill()
	<-job.done
	return nil
}

// KillSession stops and forgets every job of a session.
func (jm *JobManager) KillSession(sessionID uuid.UUID) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	for id, job := range jm.jobs {
		if job.SessionID == sessionID {
			job.reported.Store(true)
			job.kill()
			delete(jm.jobs, id)
		}
	}
}

// KillAll stops every job that is still running, as the server shuts down.
func (jm *JobManager) KillAll() {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	jm.closed = true
	for _, job := range jm.jobs {
		job.kill()
	}
}

// tail returns the last n bytes of s without splitting a character.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-n:], "")
}

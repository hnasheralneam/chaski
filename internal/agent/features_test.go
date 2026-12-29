package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

func (h *harness) approval() *Approval {
	h.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if list := h.mgr.Approvals(h.sess.ID); len(list) > 0 {
			return list[0]
		}
	}
	h.t.Fatal("no approval was requested")
	return nil
}

func TestApprovals(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if r.last().Role == "tool" {
			return text("done: " + r.last().Content)
		}
		return call("execute", `{"command":"rm -f a.txt; echo removed","approval_reason":"I need this."}`)
	})
	ctx := context.Background()
	notices := make(chan Notice, 10)
	h.mgr.Notify = func(n Notice) { notices <- n }

	h.mgr.Queue(h.sess.ID, "one", "web")
	req := h.approval()
	if n := <-notices; !n.Urgent || !strings.Contains(n.Body, "rm -f a.txt") {
		t.Fatalf("notice = %+v", n)
	}
	if s, _ := h.st.GetSession(ctx, h.sess.ID); s.Status != "waiting" {
		t.Fatalf("status = %s", s.Status)
	}
	if err := h.mgr.Decide(req.ID, DecisionDeny, "keep that file", "web"); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "keep that file")
	if err := h.mgr.Decide(req.ID, DecisionAllow, "", "web"); err != ErrApprovalGone {
		t.Fatalf("a second answer must be refused, got %v", err)
	}

	h.mgr.Queue(h.sess.ID, "two", "web")
	_ = h.mgr.Decide(h.approval().ID, DecisionSession, "", "discord")
	h.waitFor(store.KindAssistantMessage, "done: removed")

	// Allowed for the session, so the third call runs without asking.
	h.mgr.Queue(h.sess.ID, "three", "web")
	evs := h.wait("third answer", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "done: removed") == 2 })
	if n := count(evs, store.KindApprovalRequest, ""); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
}

// A request must come with the model's own sentence. A call without one goes back once, and never gets stuck.
func TestApprovalsComeWithAnExplanation(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch n {
		case 1, 4, 5:
			return call("execute", `{"command":"rm -f a.txt; echo removed"}`)
		case 2:
			return call("execute", `{"command":"rm -f a.txt; echo removed","approval_reason":"The old build is in the way."}`)
		}
		return text("done: " + r.last().Content)
	})
	h.mgr.Queue(h.sess.ID, "one", "web")
	req := h.approval()
	if req.Explanation != "The old build is in the way." || req.Subject != "rm -f a.txt; echo removed" {
		t.Fatalf("request = %+v", req)
	}
	_ = h.mgr.Decide(req.ID, DecisionAllow, "", "web")
	evs := h.waitFor(store.KindAssistantMessage, "done: removed")
	if count(evs, store.KindToolResult, "approval_reason") != 1 || count(evs, store.KindApprovalRequest, "") != 1 {
		t.Fatal("the unexplained call must go back to the model without asking the user")
	}

	h.mgr.Queue(h.sess.ID, "two", "web")
	if req = h.approval(); req.Explanation != "" {
		t.Fatalf("request = %+v", req)
	}
	_ = h.mgr.Decide(req.ID, DecisionAllow, "", "web")
	evs = h.wait("second answer", func(evs []store.Event) bool { return count(evs, store.KindAssistantMessage, "done: removed") == 2 })
	if count(evs, store.KindToolResult, "approval_reason") != 2 {
		t.Fatal("the model must be told once, not on every call")
	}
}

func TestStopWhileWaitingForApproval(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(int, wireReq) string {
		return call("execute", `{"command":"sudo id","approval_reason":"I need this."}`)
	})
	h.mgr.Queue(h.sess.ID, "go", "web")
	h.approval()
	h.mgr.Stop(h.sess.ID)
	evs := h.waitFor(store.KindRunInterrupted, "stopped")
	if count(evs, store.KindApprovalDecision, "canceled") != 1 || len(h.mgr.Approvals(h.sess.ID)) != 0 {
		t.Fatal("stopping must cancel the request")
	}
}

func TestRewindReplacesHistory(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string { return text("answer " + string(rune('0'+n))) })
	ctx := context.Background()
	for _, m := range []string{"first", "second"} {
		if r := h.mgr.Run(ctx, h.sess.ID, m, "web"); r.Status != TurnOK {
			t.Fatalf("%+v", r)
		}
	}
	evs, _ := h.st.ListEvents(ctx, h.sess.ID)
	var second int64
	for _, ev := range evs {
		if ev.Kind == store.KindUserMessage {
			second = ev.Seq
		}
	}
	branch, err := h.st.Branch(ctx, h.sess.ID, second-1)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.mgr.Rewind(ctx, h.sess.ID, second); err != nil {
		t.Fatal(err)
	}
	if err := h.mgr.Rewind(ctx, h.sess.ID, second); err == nil {
		t.Fatal("a message that was taken back cannot be taken back again")
	}
	h.mgr.Run(ctx, h.sess.ID, "second, edited", "web")
	h.mgr.Run(ctx, branch.ID, "on the branch", "web")
	for i, want := range map[int]string{2: "second, edited", 3: "on the branch"} {
		msgs := h.reqs[i].Messages
		if len(msgs) != 4 || msgs[2].Content != "answer 1" || msgs[3].Content != want {
			t.Fatalf("request %d = %+v", i, msgs)
		}
	}
	u, err := h.st.Usage(ctx, time.Now().Add(-time.Hour), "UTC")
	if err != nil || len(u.Models) != 1 || u.Models[0].Calls != 4 {
		t.Fatalf("copied events must not be counted twice: %+v %v", u, err)
	}
}

func TestSubagentIsAChildSession(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch {
		case n == 1:
			return call("subagent", `{"description":"Count files","task":"count them"}`)
		case strings.HasSuffix(r.last().Content, "count them"):
			return call("execute", `{"command":"sudo ls","approval_reason":"I need this."}`)
		case r.last().Role == "tool" && strings.Contains(r.last().Content, "declined"):
			return text("could not count")
		}
		return text("parent done")
	})
	ctx := context.Background()
	h.mgr.Queue(h.sess.ID, "go", "web")
	req := h.approval()
	if req.RootID != h.sess.ID || req.SessionID == h.sess.ID {
		t.Fatalf("a subagent's request must show in its parent: %+v", req)
	}
	if kids, err := h.st.ChildSessions(ctx, h.sess.ID); err != nil || len(kids) != 1 || kids[0].Turns != 1 {
		t.Fatalf("a working subagent must report its turns: %+v %v", kids, err)
	}
	_ = h.mgr.Decide(req.ID, DecisionDeny, "", "web")
	h.waitFor(store.KindAssistantMessage, "parent done")
	kids, _ := h.st.ChildSessions(ctx, h.sess.ID)
	if len(kids) != 1 || kids[0].Title != "Count files" || kids[0].Status != "idle" {
		t.Fatalf("children = %+v", kids)
	}
	if evs, _ := h.st.ListEvents(ctx, kids[0].ID); count(evs, store.KindAssistantMessage, "could not count") != 1 {
		t.Fatal("the child must keep its own transcript")
	}
	if list, _ := h.st.ListSessions(ctx, 10); len(list) != 1 {
		t.Fatalf("subagents must stay out of the session list: %d", len(list))
	}
}

func TestBackgroundJobWakesSession(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		switch n {
		case 1:
			return call("execute", `{"command":"sleep 0.4; echo built","run_in_background":true}`)
		case 2:
			return text("started")
		}
		return text("saw it")
	})
	h.mgr.Queue(h.sess.ID, "build", "web")
	evs := h.waitFor(store.KindAssistantMessage, "saw it")
	if count(evs, store.KindUserMessage, "built") != 1 {
		t.Fatal("the job's output must reach the agent")
	}
}

func TestImagesAndRepeats(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if n <= 3 {
			return call("wiki_list", `{}`)
		}
		return text("ok")
	})
	ctx := context.Background()
	sess, err := h.st.CreateSession(ctx, store.NewSession{WorkspacePath: t.TempDir(), Header: h.sess.RequestHeader})
	if err != nil {
		t.Fatal(err)
	}
	h.mgr.Run(ctx, sess.ID, "hi", "web")
	h.mgr.Run(ctx, sess.ID, "again", "web")
	if c := h.reqs[3].last().Content; !strings.Contains(c, "same call 3 times") {
		t.Fatalf("a repeated call needs a reminder: %q", c)
	}

	img := store.Attachment{SHA256: "x", Mime: "image/png", Name: "a.png", Width: 1, Height: 1}
	h.mgr.Queue(sess.ID, "look", "web", img)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s, _ := h.st.DeriveSurface(ctx, sess.ID)
		if m := s.Messages[len(s.Messages)-1]; m.Role == "assistant" && len(s.Messages[len(s.Messages)-2].Images) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the image is missing from the conversation")
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, _ := json.Marshal(store.WireMessage{Role: "user", Content: "look", ImageURLs: []string{"data:x"}})
	if string(raw) != `{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:x"}}]}` {
		t.Fatalf("wire = %s", raw)
	}
}

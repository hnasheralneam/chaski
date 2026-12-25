package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestQuestionFormattingAndPlanRules(t *testing.T) {
	prompts := normalizePrompts([]QuestionPrompt{
		{Question: "  Pick one  ", Choices: []string{" A ", "", "B"}},
		{Question: "   "},
		{Question: "Extras?", Choices: []string{"X", "Y"}, MultiSelect: true},
	})
	if len(prompts) != 2 || len(prompts[0].Choices) != 2 || prompts[0].Choices[0] != "A" {
		t.Fatalf("normalizePrompts = %+v", prompts)
	}
	got := FormatQuestionAnswers(prompts, []QuestionAnswer{
		{Question: "Pick one", Selected: []string{"A"}},
		{Question: "Extras?", Selected: []string{"X", "Y"}, Text: "and Z"},
	}, "")
	if !strings.Contains(got, "Q: Pick one\nA: A") || !strings.Contains(got, "Q: Extras?\nA: X; Y; and Z") {
		t.Fatalf("FormatQuestionAnswers = %q", got)
	}

	allowed := []config.ToolSpec{
		{Name: "read", Handler: "builtin"},
		{Name: "glob", Handler: "builtin"},
		{Name: "grep", Handler: "builtin"},
		{Name: "browser", Handler: "builtin"},
		{Name: "question", Handler: "builtin"},
		{Name: "todo_write", Handler: "builtin"},
		{Name: "subagent", Handler: "builtin"},
		{Name: "mcp_read", Handler: "mcp", ReadOnly: true},
	}
	for _, s := range allowed {
		if !isPlanAllowed(s) {
			t.Fatalf("expected %s (%s) to be allowed in plan mode", s.Name, s.Handler)
		}
	}
	denied := []config.ToolSpec{
		{Name: "write", Handler: "builtin"},
		{Name: "edit", Handler: "builtin"},
		{Name: "execute", Handler: "builtin"},
		{Name: "coding_agent", Handler: "builtin"},
		{Name: "wiki_write", Handler: "builtin"},
		{Name: "mcp_write", Handler: "mcp", ReadOnly: false},
		{Name: "custom_exec", Handler: "exec"},
	}
	for _, s := range denied {
		if isPlanAllowed(s) {
			t.Fatalf("expected %s (%s) to be denied in plan mode", s.Name, s.Handler)
		}
	}
}

func TestQuestionTool(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if r.last().Role == "tool" {
			return text("received:\n" + r.last().Content)
		}
		if n == 1 {
			return call("question", `{"questions":[{"question":"Pick a database","choices":["Postgres","SQLite"]},{"question":"Extra features?","choices":["Auth","Metrics"],"multi_select":true}]}`)
		}
		return call("question", `{"questions":[{"question":"Continue?"}]}`)
	})
	ctx := context.Background()
	notices := make(chan Notice, 10)
	h.mgr.Notify = func(n Notice) { notices <- n }

	h.mgr.Queue(h.sess.ID, "start", "web")
	req := h.approval()
	if !req.IsQuestion() || len(req.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %+v", req)
	}
	if n := <-notices; !n.Urgent || !strings.Contains(n.Body, "Pick a database") {
		t.Fatalf("notice = %+v", n)
	}
	if s, _ := h.st.GetSession(ctx, h.sess.ID); s.Status != "waiting" {
		t.Fatalf("status = %s, want waiting", s.Status)
	}

	err := h.mgr.AnswerQuestion(req.ID, []QuestionAnswer{
		{Question: "Pick a database", Selected: []string{"Postgres"}},
		{Question: "Extra features?", Selected: []string{"Auth", "Metrics"}, Text: "plus tracing"},
	}, "", SourceWeb)
	if err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "Postgres")
	h.waitFor(store.KindAssistantMessage, "Auth; Metrics; plus tracing")

	// Second call: user dismisses the question.
	h.mgr.Queue(h.sess.ID, "again", "web")
	req2 := h.approval()
	if err := h.mgr.Decide(req2.ID, DecisionDeny, "never mind", SourceWeb); err != nil {
		t.Fatal(err)
	}
	h.waitFor(store.KindAssistantMessage, "never mind")
}

func TestPlanMode(t *testing.T) {
	ctx := context.Background()
	var seenPlanPrompt bool
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		for _, m := range r.Messages {
			if m.Role == "user" && strings.Contains(m.Content, "[Mode: plan (read-only)") {
				seenPlanPrompt = true
			}
		}
		switch n {
		case 1:
			// Allowed in plan mode: read
			return call("read", `{"path":"note.txt"}`)
		case 2:
			// Denied in plan mode: write
			return call("write", `{"path":"out.txt","content":"nope"}`)
		case 3:
			// Denied in plan mode: execute
			return call("execute", `{"command":"echo hi"}`)
		case 4:
			return text("plan: " + r.last().Content)
		case 5:
			// After switching to full mode: write succeeds
			return call("write", `{"path":"out.txt","content":"yes"}`)
		default:
			return text("executed: " + r.last().Content)
		}
	})

	if err := os.WriteFile(filepath.Join(h.sess.WorkspacePath, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpdateSessionOptions(ctx, h.sess.ID, "", store.ApprovalPlan, nil); err != nil {
		t.Fatal(err)
	}

	res := h.mgr.Run(ctx, h.sess.ID, "make a plan", SourceWeb)
	if res.Status != TurnOK {
		t.Fatalf("plan turn failed: %+v", res)
	}
	if !seenPlanPrompt {
		t.Fatal("expected plan mode context block in user message")
	}
	if !strings.Contains(res.Answer, "denied in plan mode") {
		t.Fatalf("expected plan mode denial in tool result, got %q", res.Answer)
	}
	if _, err := os.Stat(filepath.Join(h.sess.WorkspacePath, "out.txt")); err == nil {
		t.Fatal("write should not have succeeded in plan mode")
	}

	// Switch to full mode and execute.
	if err := h.st.UpdateSessionOptions(ctx, h.sess.ID, "", store.ApprovalFull, nil); err != nil {
		t.Fatal(err)
	}
	res2 := h.mgr.Run(ctx, h.sess.ID, "Approved. Execute the plan.", SourceWeb)
	if res2.Status != TurnOK {
		t.Fatalf("exec turn failed: %+v", res2)
	}
	raw, err := os.ReadFile(filepath.Join(h.sess.WorkspacePath, "out.txt"))
	if err != nil || string(raw) != "yes" {
		t.Fatalf("expected out.txt to be written in full mode, got %q, err=%v", string(raw), err)
	}
}

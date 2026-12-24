package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
)

func TestShownImages(t *testing.T) {
	answer := "![a](one.png) ![b](<my pics/two.png>) ![c](three%20x.png \"title\") ![d](https://x.org/r.png) `![e](code.png)`\n" +
		"```md\n![f](fence.png)\n```\n```html\n<img alt=\"label.png\" src='four.jpg'><style>a{background:url(five.webp)}</style><script>const a=`p/${n}.png`, b=\"six.gif\"</script>\n```\n"
	got := shownImages(answer)
	slices.Sort(got)
	if want := []string{"five.webp", "four.jpg", "my pics/two.png", "one.png", "six.gif", "three x.png"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBrokenImageIsCorrected(t *testing.T) {
	h := newHarness(t, &config.Config{}, func(n int, r wireReq) string {
		if n == 1 {
			return text("Here: ![ok](near.png) ![hero](gone.png)")
		}
		if n == 3 {
			return text("Still ![hero](gone.png)")
		}
		return text("Fixed: ![hero](out/near.png)")
	})
	if err := os.MkdirAll(filepath.Join(h.sess.WorkspacePath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.sess.WorkspacePath, "out", "near.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := h.mgr.Run(t.Context(), h.sess.ID, "show me", "web"); r.Status != TurnOK || !strings.HasPrefix(r.Answer, "Fixed") {
		t.Fatalf("result = %+v", r)
	}
	if note := h.reqs[1].last(); note.Role != "user" || !strings.Contains(note.Content, "gone.png") || strings.Contains(note.Content, "near.png") {
		t.Fatalf("note = %+v", note)
	}
	// One attempt per turn, so a model that cannot fix it does not loop.
	if r := h.mgr.Run(t.Context(), h.sess.ID, "again", "web"); r.Status != TurnOK || len(h.reqs) != 4 {
		t.Fatalf("result = %+v after %d requests", r, len(h.reqs))
	}
}

func TestAutoContinueFollowsThePlan(t *testing.T) {
	plan := func(done string) string {
		return call("todo_write", `{"todos":[{"content":"a","status":"`+done+`"},{"content":"b","status":"pending"}]}`)
	}
	reply := func(n int, _ wireReq) string {
		switch n {
		case 1:
			return plan("pending")
		case 3:
			return plan("completed")
		}
		return call("wiki_list", `{}`)
	}
	h := newHarness(t, &config.Config{Agent: config.AgentConfig{MaxSteps: 2, AutoContinue: true}}, reply)
	if r := h.mgr.Run(t.Context(), h.sess.ID, "go", "web"); r.Status != TurnPaused {
		t.Fatalf("result = %+v", r)
	}
	evs := h.waitFor(store.KindSystemNotice, "Paused after 6 steps") // two stretches in which the plan changed, then none
	if count(evs, store.KindSystemNotice, "Continued after") != 2 || count(evs, store.KindSystemNotice, `"plan_left": 1`)+count(evs, store.KindSystemNotice, `"plan_left":1`) != 1 {
		t.Fatal("wrong notices")
	}

	h = newHarness(t, &config.Config{Agent: config.AgentConfig{MaxSteps: 2}}, reply)
	h.mgr.Run(t.Context(), h.sess.ID, "go", "web")
	h.waitFor(store.KindSystemNotice, "Paused after 2 steps")
}

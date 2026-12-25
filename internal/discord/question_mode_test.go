package discord

import (
	"context"
	"strings"
	"testing"
	"time"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)

func TestQuestionComponentsLayout(t *testing.T) {
	req := &agent.Approval{
		ID: uuid.New(),
		Questions: []agent.QuestionPrompt{
			{Question: "Pick color", Choices: []string{"Red", "Blue"}, MultiSelect: true},
		},
	}
	sel := map[int]map[int]bool{0: {1: true}}
	txt := questionText(req, sel)
	if !strings.Contains(txt, "Pick color") || !strings.Contains(txt, "✓ Blue") {
		t.Fatalf("questionText = %q", txt)
	}
	rows := questionComponents(req, sel)
	if len(rows) != 2 {
		t.Fatalf("expected 2 action rows (choices + controls), got %d", len(rows))
	}
}

func TestDiscordModeAndQuestion(t *testing.T) {
	calls := 0
	h := newBridgeTest(t, &config.Config{}, func(body string) string {
		calls++
		if calls == 1 {
			return `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"question","arguments":"{\"questions\":[{\"question\":\"Pick one\",\"choices\":[\"Alpha\",\"Beta\"]}]}"}}]}}]}` + "\n\ndata: [DONE]\n\n"
		}
		return `data: {"choices":[{"delta":{"content":"You picked Alpha"}}]}` + "\n\ndata: [DONE]\n\n"
	})
	ctx := context.Background()

	// Start a session in plan mode using !plan
	h.say("home", "m1", "!plan inspect the repo")
	var sess *store.Session
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		list, err := h.st.ListSessions(ctx, 10, false)
		if err == nil && len(list) > 0 {
			sess = &list[0]
			break
		}
	}
	if sess == nil || sess.DiscordThreadID == nil {
		t.Fatal("expected session with discord thread")
	}
	if sess.Approval != store.ApprovalPlan {
		t.Fatalf("approval = %q, want plan", sess.Approval)
	}

	// Wait for the question to be posted to Discord.
	var qid string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h.b.mu.Lock()
		for id := range h.b.questions {
			qid = id.String()
		}
		h.b.mu.Unlock()
		if qid != "" {
			break
		}
	}
	if qid == "" {
		t.Fatal("expected Discord question to be posted")
	}

	// Click the first choice button ("Alpha").
	h.b.onInteractionCreate(h.b.dg, &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:        "i1",
			Token:     "tok",
			GuildID:   "g",
			ChannelID: *sess.DiscordThreadID,
			Type:      discordgo.InteractionMessageComponent,
			Data:      discordgo.MessageComponentInteractionData{CustomID: "question:" + qid + ":c:0:0"},
		},
	})

	// Wait for the assistant to finish with the answer.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if h.fake.count("POST", "You picked Alpha") > 0 {
			break
		}
	}
	if h.fake.count("POST", "You picked Alpha") == 0 {
		t.Fatalf("expected Discord thread to receive assistant reply; log=%v", h.fake.log)
	}

	// Switch mode to full via !mode full.
	h.say(*sess.DiscordThreadID, "m2", "!mode full")
	updated, err := h.st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Approval != store.ApprovalFull {
		t.Fatalf("approval after !mode full = %q, want full", updated.Approval)
	}
	if !strings.Contains(strings.Join(h.fake.log, "\n"), "Mode set to **full**") {
		t.Fatal("expected mode confirmation in Discord")
	}
}

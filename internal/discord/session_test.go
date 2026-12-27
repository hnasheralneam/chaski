package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"chaski/internal/agent"
	"chaski/internal/blobs"
	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
	"chaski/internal/tools"
	"chaski/internal/wiki"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)

// fakeDiscord answers the client's requests in place of discord.com and remembers them.
type fakeDiscord struct {
	mu   sync.Mutex
	log  []string
	next int
}

func (f *fakeDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	_, path, _ := strings.Cut(r.URL.Path, "/api/v")
	_, path, _ = strings.Cut(path, "/")
	f.log = append(f.log, r.Method+" "+path+" "+string(body))
	f.next++
	id := fmt.Sprintf("n%d", f.next)
	channel, _, _ := strings.Cut(strings.TrimPrefix(path, "channels/"), "/")
	reply := map[string]any{"id": id, "channel_id": channel}
	if strings.HasSuffix(path, "/threads") {
		reply = map[string]any{"id": "thread-" + id, "parent_id": "home"}
	} else if r.Method == http.MethodGet {
		reply = map[string]any{"id": strings.TrimPrefix(path, "channels/"), "parent_id": "home"}
	}
	raw, _ := json.Marshal(reply)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
}

func (f *fakeDiscord) count(method, part string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, line := range f.log {
		if strings.HasPrefix(line, method+" ") && strings.Contains(line, part) {
			n++
		}
	}
	return n
}

type bridgeTest struct {
	*testing.T
	b    *Bridge
	st   *store.Store
	mgr  *agent.Manager
	fake *fakeDiscord
}

func newBridgeTest(t *testing.T, cfg *config.Config, reply func(body string) string) *bridgeTest {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		out := reply(string(raw))
		if out == "HANG" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, out)
	}))
	t.Cleanup(model.Close)
	st, ws := storetest.New(t), t.TempDir()
	w, err := wiki.New(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Workspace = config.WorkspaceConfig{Path: ws, ConfigDir: "../defaults/files"}
	cfg.LiteLLM = config.LiteLLMConfig{DefaultAlias: "main", Models: map[string]config.ModelConfig{"main": {Model: "m"}}}
	cfg.Discord = config.DiscordConfig{BotToken: "none", ChannelID: "home"}
	bl := blobs.New(t.TempDir(), st)
	mgr := agent.NewManager(cfg, st, llm.NewClient(model.URL, ""), tools.NewRegistry(cfg, st, w, bl), w)
	mgr.SetCompactor(compaction.New(cfg, st, llm.NewClient(model.URL, "")))
	b, err := New(cfg, st, mgr, bl)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeDiscord{}
	b.dg.Client = &http.Client{Transport: fake}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); mgr.Shutdown() })
	go b.watchEvents(ctx)
	go b.watchStreams(ctx)
	time.Sleep(150 * time.Millisecond) // both watchers listen
	return &bridgeTest{t, b, st, mgr, fake}
}

func (h *bridgeTest) say(channel, id, text string) {
	h.b.onMessageCreate(h.b.dg, &discordgo.MessageCreate{Message: &discordgo.Message{ID: id, ChannelID: channel, GuildID: "g", Content: text, Author: &discordgo.User{ID: "u"}}})
}

func (h *bridgeTest) command(channel, name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) {
	h.b.onInteractionCreate(h.b.dg, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", ChannelID: channel,
		Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: name, Options: opts}}})
}

func (h *bridgeTest) until(method, part string) {
	h.Helper()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		if h.fake.count(method, part) > 0 {
			return
		}
	}
	h.fake.mu.Lock()
	defer h.fake.mu.Unlock()
	h.Fatalf("Discord never got %s %s:\n%s", method, part, strings.Join(h.fake.log, "\n"))
}

func (h *bridgeTest) thread() (*store.Session, string) {
	h.Helper()
	list, err := h.st.ListSessions(context.Background(), 10)
	if err != nil || len(list) != 1 || list[0].DiscordThreadID == nil {
		h.Fatalf("sessions = %+v %v", list, err)
	}
	return &list[0], *list[0].DiscordThreadID
}

func said(text string) string {
	raw, _ := json.Marshal(text)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", raw)
}

func called(text, command string) string {
	raw, _ := json.Marshal(text)
	args, _ := json.Marshal(fmt.Sprintf(`{"command":%q}`, command))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s,\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"execute\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", raw, args)
}

func TestASessionWithoutAThreadIsAskedAboutOnceAStep(t *testing.T) {
	h := newBridgeTest(t, &config.Config{}, func(string) string { return said("unused") })
	// A hidden session, such as a subagent's, never gets a thread.
	sess, err := h.st.CreateSession(context.Background(), store.NewSession{Title: "a subagent", WorkspacePath: "/tmp", Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	var lookups atomic.Int32
	h.b.lookup = func(ctx context.Context, id uuid.UUID) (*store.SessionMeta, error) {
		lookups.Add(1)
		return h.st.GetSessionMeta(ctx, id)
	}
	stream := func(delta string) {
		h.mgr.Broadcast(agent.StreamEvent{Type: "assistant_delta", SessionID: sess.ID.String(), Delta: delta})
	}
	for range 3 {
		stream("delta-one")
	}
	h.mgr.Broadcast(agent.StreamEvent{Type: "assistant_end", SessionID: sess.ID.String()})
	stream("delta-two") // the next step asks again
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && lookups.Load() < 2; time.Sleep(15 * time.Millisecond) {
	}
	time.Sleep(100 * time.Millisecond)
	if n := lookups.Load(); n != 2 {
		t.Fatalf("the session was looked up %d times; it is once for each of the two steps", n)
	}
	if h.fake.count("POST", "delta-") != 0 {
		t.Fatalf("a session without a thread was streamed to Discord:\n%s", strings.Join(h.fake.log, "\n"))
	}
}

func TestMessageBecomesASessionWithOneThread(t *testing.T) {
	h := newBridgeTest(t, &config.Config{}, func(body string) string {
		if strings.Contains(body, `"role":"tool"`) {
			return said("The answer is 4. @everyone")
		}
		return called("Let me look.", "echo 4")
	})
	h.say("elsewhere", "m0", "not for me")
	h.b.onMessageCreate(h.b.dg, &discordgo.MessageCreate{Message: &discordgo.Message{ID: "x", ChannelID: "home", Content: "a direct message", Author: &discordgo.User{}}})
	h.say("home", "m1", "what is 2+2?")
	h.until("POST", "The answer is 4.")
	h.until("POST", `"content":"Let me look."`)
	time.Sleep(200 * time.Millisecond)
	if n := h.fake.count("POST", "/threads"); n != 1 {
		t.Fatalf("%d threads were started", n)
	}
	if h.fake.count("POST", "started from Web") != 0 || h.fake.count("POST", "Let me look.The") != 0 {
		t.Fatalf("log: %s", strings.Join(h.fake.log, "\n"))
	}
	if h.fake.count("POST", `"parse":null`)+h.fake.count("POST", `"allowed_mentions":{`) == 0 {
		t.Fatal("an answer could notify everyone")
	}
	sess, thread := h.thread()
	_ = h.st.UpdateSessionTitle(context.Background(), sess.ID, "Sums")
	h.until("PATCH", "channels/"+thread+` {"name":"Sums"`)
}

func TestThreadCommands(t *testing.T) {
	h := newBridgeTest(t, &config.Config{}, func(body string) string {
		if strings.Contains(body, "aside?") {
			return said("an aside")
		}
		return "HANG"
	})
	h.say("home", "m1", "start")
	_, thread := h.thread()
	busy := func(want bool) {
		t.Helper()
		sess, _ := h.thread()
		for deadline := time.Now().Add(5 * time.Second); h.mgr.Actor(sess.ID).IsBusy() != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("busy stayed %v", !want)
			}
		}
	}
	busy(true)
	time.Sleep(200 * time.Millisecond) // the bridge has seen the first run start
	h.say(thread, "m2", "wait for me")
	h.until("PUT", "messages/m2/reactions/⏳")
	h.say(thread, "m3", "!btw aside?")
	h.until("POST", "an aside")
	h.command(thread, "compact")
	h.until("POST", "Could not compact")
	h.command(thread, "interrupt", &discordgo.ApplicationCommandInteractionDataOption{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "do this"})
	h.until("POST", "Interrupted active run.")
	h.until("DELETE", "messages/m2/reactions/⏳")
	h.command(thread, "stop")
	busy(false)
	h.command(thread, "continue")
	h.until("POST", "Continuing.")
	busy(true)
	h.say(thread, "m4", "!interrupt")
	busy(false)
}

func TestApprovalButtons(t *testing.T) {
	cfg := &config.Config{}
	h := newBridgeTest(t, cfg, func(body string) string {
		if strings.Contains(body, `"role":"tool"`) {
			return said("finished")
		}
		return called("", "rm -rf build")
	})
	header, err := cfg.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := h.st.CreateSession(context.Background(), store.NewSession{Title: "From the web", WorkspacePath: t.TempDir(), Header: header, Approval: store.ApprovalAsk})
	if err != nil {
		t.Fatal(err)
	}
	h.until("POST", "started from Web")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if s, _ := h.st.GetSession(context.Background(), sess.ID); s.DiscordThreadID != nil {
			sess = s
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no thread was linked")
		}
	}
	h.mgr.Queue(sess.ID, "clean up", agent.SourceWeb)
	h.until("POST", "**Web:** clean up")
	h.until("POST", "Approval needed")
	waiting := h.mgr.Approvals(sess.ID)
	if len(waiting) != 1 {
		t.Fatalf("%+v", waiting)
	}
	press := func(id uuid.UUID, channel string) {
		h.b.onInteractionCreate(h.b.dg, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", ChannelID: channel,
			Type: discordgo.InteractionMessageComponent, Data: discordgo.MessageComponentInteractionData{CustomID: "approval:" + id.String() + ":allow"}}})
	}
	press(waiting[0].ID, "another-channel")
	press(uuid.New(), *sess.DiscordThreadID)
	if len(h.mgr.Approvals(sess.ID)) != 1 || h.fake.count("POST", "no longer waiting") != 2 {
		t.Fatal("a button outside the thread was accepted")
	}
	press(waiting[0].ID, *sess.DiscordThreadID)
	h.until("PATCH", "Allowed once.")
	h.until("POST", "finished")
}

func TestAttachments(t *testing.T) {
	files := httptest.NewServer(http.FileServerFS(nil))
	files.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "some notes")
	})
	defer files.Close()
	h := newBridgeTest(t, &config.Config{}, func(string) string { return said("ok") })
	got := h.b.receive(context.Background(), &discordgo.MessageCreate{Message: &discordgo.Message{ChannelID: "c", Attachments: []*discordgo.MessageAttachment{
		{Filename: "notes.txt", URL: files.URL + "/ok", Size: 10}, {Filename: "gone.txt", URL: files.URL + "/gone"}, {Filename: "huge.bin", URL: files.URL + "/ok", Size: maxAttachment + 1},
	}}})
	if len(got) != 1 || !slices.ContainsFunc(got, func(a store.Attachment) bool { return a.Name == "notes.txt" && a.Path != "" }) {
		t.Fatalf("%+v", got)
	}
	if h.fake.count("POST", "Could not read the attachment") != 2 {
		t.Fatal("lost files must be reported")
	}
}

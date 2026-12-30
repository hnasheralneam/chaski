package peer

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"chaski/internal/agent"
	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/store/storetest"

	"github.com/google/uuid"
)

// TestRealRelayPair drives the real Chaski peer manager against a real chaski-relay process. Set CHASKI_RELAY_BIN
// to a built relay binary, or run test/relaypair/run.py. The in-process fakeRelay remains for fast unit tests.
func TestRealRelayPair(t *testing.T) {
	relayBinary := os.Getenv("CHASKI_RELAY_BIN")
	if relayBinary == "" {
		t.Skip("CHASKI_RELAY_BIN is not set; build the relay and run test/relaypair/run.py")
	}
	base, adminToken := startRelay(t, relayBinary)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	var events capturedEvents
	mgrA, stA := newPairManager(t, ctx, nil)
	mgrB, stB := newPairManager(t, ctx, events.record)

	srvA := joinRelay(t, ctx, mgrA, stA, inviteFor(t, base, adminToken, "alice"), "Alice")
	srvB := joinRelay(t, ctx, mgrB, stB, inviteFor(t, base, adminToken, "bob"), "Bob")

	// Keep Bob's manager from starting model turns; this test is about the wire, not model behavior.
	inbox := "inbox_only"
	if _, err := stB.UpdatePeerServer(ctx, srvB.ID, store.PeerServerPatch{Mode: &inbox}); err != nil {
		t.Fatal(err)
	}

	generalA, err := stA.GetPeerChannelByRemote(ctx, srvA.ID, "general")
	if err != nil {
		t.Fatal(err)
	}
	generalB, err := stB.GetPeerChannelByRemote(ctx, srvB.ID, "general")
	if err != nil {
		t.Fatal(err)
	}

	// A human message reaches the other manager and is stored under our own channel row.
	if err := mgrA.SendHumanMessage(ctx, generalA.ID, "hello from alice"); err != nil {
		t.Fatal(err)
	}
	waitPeerMessage(t, stB, generalB.ID, "hello from alice")

	// Creating a channel broadcasts channel.new to every connected manager on an unmanaged relay.
	// On an admin-managed relay (started with -admin-token), only admins may create channels.
	openInvite := startUnmanagedRelay(t, relayBinary)
	openMgrA, openStA := newPairManager(t, ctx, nil)
	openMgrB, openStB := newPairManager(t, ctx, nil)
	openSrvA := joinRelay(t, ctx, openMgrA, openStA, openInvite, "Alice")
	openSrvB := joinRelay(t, ctx, openMgrB, openStB, openInvite, "Bob")
	routesA, err := openMgrA.CreateChannel(ctx, openSrvA.ID, "routes")
	if err != nil {
		t.Fatal(err)
	}
	if routesA.Name != "routes" {
		t.Fatalf("expected routes channel, got %+v", routesA)
	}
	waitPeerChannel(t, openStB, openSrvB.ID, func(ch store.PeerChannel) bool { return ch.Name == "routes" })

	// A direct chat opens for both sides and carries a message.
	dmA, err := mgrA.OpenDM(ctx, srvA.ID, srvB.MemberID)
	if err != nil {
		t.Fatal(err)
	}
	if dmA.Kind != "dm" || dmA.PeerMemberID != srvB.MemberID {
		t.Fatalf("unexpected dm channel: %+v", dmA)
	}
	dmB := waitPeerChannel(t, stB, srvB.ID, func(ch store.PeerChannel) bool { return ch.Kind == "dm" })
	if err := mgrA.SendHumanMessage(ctx, dmA.ID, "private hello"); err != nil {
		t.Fatal(err)
	}
	waitPeerMessage(t, stB, dmB.ID, "private hello")

	// Typing is reported by the other manager.
	if err := mgrA.SendTyping(ctx, generalA.ID, "human", true); err != nil {
		t.Fatal(err)
	}
	events.wait(t, "peer_typing", func(ev agent.StreamEvent) bool {
		data, ok := ev.Data.(map[string]any)
		return ok && data["active"] == true
	})

	// An HTML attachment round-trips through the relay's HTTP attachment API and stays a download.
	attachment, err := mgrA.UploadAttachment(ctx, srvA.ID, "invoice.html", "text/html", []byte("<script>window.pwned=1</script>"))
	if err != nil {
		t.Fatal(err)
	}
	if err := mgrA.SendHumanMessage(ctx, generalA.ID, "see attached", attachment); err != nil {
		t.Fatal(err)
	}
	waitPeerMessage(t, stB, generalB.ID, "see attached")
	data, contentType, disposition, err := mgrA.DownloadAttachment(ctx, srvA.ID, attachment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "window.pwned") {
		t.Fatalf("attachment bytes = %q", data)
	}
	if contentType != "application/octet-stream" || !strings.HasPrefix(disposition, "attachment") {
		t.Fatalf("attachment headers = %q %q", contentType, disposition)
	}

	// A fresh manager joining later gets the persisted history through backfill.
	mgrC, stC := newPairManager(t, ctx, nil)
	srvC := joinRelay(t, ctx, mgrC, stC, inviteFor(t, base, adminToken, "carol"), "Carol")
	generalC, err := stC.GetPeerChannelByRemote(ctx, srvC.ID, "general")
	if err != nil {
		waitPeerChannel(t, stC, srvC.ID, func(ch store.PeerChannel) bool { return ch.RemoteID == "general" })
		generalC, err = stC.GetPeerChannelByRemote(ctx, srvC.ID, "general")
		if err != nil {
			t.Fatal(err)
		}
	}
	waitPeerMessage(t, stC, generalC.ID, "hello from alice")

	// Revocation closes Bob's connection with an error explaining why and keeps him out.
	revokeMember(t, base, adminToken, "bob")
	waitPeerServer(t, stB, srvB.ID, "error", "revoked")
}

type capturedEvents struct {
	mu     sync.Mutex
	events []agent.StreamEvent
}

func (c *capturedEvents) record(event agent.StreamEvent) {
	c.mu.Lock()
	c.events = append(c.events, event)
	c.mu.Unlock()
}

func (c *capturedEvents) wait(t *testing.T, kind string, ok func(agent.StreamEvent) bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		for _, event := range c.events {
			if event.Type == kind && ok(event) {
				c.mu.Unlock()
				return
			}
		}
		c.mu.Unlock()
		time.Sleep(15 * time.Millisecond)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t.Fatalf("never saw %s event in %+v", kind, c.events)
}

func startUnmanagedRelay(t *testing.T, binary string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	logPath := filepath.Join(t.TempDir(), "relay.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "serve",
		"-addr", addr, "-data", t.TempDir(), "-name", "Open Club",
		"-public-url", "http://"+addr,
	)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		_ = logFile.Close()
	})
	base := "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(base + "/healthz")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				raw, _ := os.ReadFile(logPath)
				for _, line := range strings.Split(string(raw), "\n") {
					if idx := strings.Index(line, "first boot invite"); idx >= 0 {
						rest := line[idx:]
						for _, scheme := range []string{"ws://", "wss://", "chaski://"} {
							if uriIdx := strings.Index(rest, scheme); uriIdx >= 0 {
								return strings.TrimSpace(rest[uriIdx:])
							}
						}
					}
				}
				t.Fatalf("relay became healthy without printing first boot invite:\n%s", raw)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, _ := os.ReadFile(logPath)
	t.Fatalf("unmanaged relay did not become healthy:\n%s", raw)
	return ""
}

func startRelay(t *testing.T, binary string) (base, adminToken string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	adminToken = "pair-admin-token"
	logPath := filepath.Join(t.TempDir(), "relay.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "serve",
		"-addr", addr, "-data", t.TempDir(), "-name", "Pair Club",
		"-public-url", "http://"+addr, "-admin-token", adminToken,
	)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		_ = logFile.Close()
	})
	base = "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(base + "/healthz")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return base, adminToken
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, _ := os.ReadFile(logPath)
	t.Fatalf("relay did not become healthy:\n%s", raw)
	return "", ""
}

func inviteFor(t *testing.T, base, adminToken, external string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"max_uses": 1, "expires_hours": 1, "external_user": external, "display_name": strings.ToUpper(external[:1]) + external[1:],
	})
	request, _ := http.NewRequest(http.MethodPost, base+"/v1/admin/invites", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var out struct {
		InviteURI string `json:"invite_uri"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&out) != nil || out.InviteURI == "" {
		t.Fatalf("create invite: %s", response.Status)
	}
	return out.InviteURI
}

func newPairManager(t *testing.T, ctx context.Context, broadcast func(agent.StreamEvent)) (*Manager, *store.Store) {
	t.Helper()
	st := storetest.New(t)
	tmp := t.TempDir()
	cfg := &config.Config{Workspace: config.WorkspaceConfig{ConfigDir: tmp, Path: tmp}}
	mgr, err := NewManager(ctx, cfg, st, nil, nil, broadcast, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Shutdown)
	return mgr, st
}

func joinRelay(t *testing.T, ctx context.Context, mgr *Manager, st *store.Store, invite, name string) store.PeerServer {
	t.Helper()
	srv, err := mgr.JoinServer(ctx, invite, name)
	if err != nil {
		t.Fatalf("join relay: %v", err)
	}
	waitPeerServer(t, st, srv.ID, "connected", "")
	return srv
}

func waitPeerMessage(t *testing.T, st *store.Store, channelID uuid.UUID, body string) store.PeerMessage {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last []store.PeerMessage
	for time.Now().Before(deadline) {
		last, _ = st.ListPeerMessages(context.Background(), channelID, 100)
		for _, message := range last {
			if message.Body == body {
				return message
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("message %q never arrived; stored: %+v", body, last)
	return store.PeerMessage{}
}

func waitPeerChannel(t *testing.T, st *store.Store, serverID uuid.UUID, match func(store.PeerChannel) bool) store.PeerChannel {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last []store.PeerChannel
	for time.Now().Before(deadline) {
		last, _ = st.ListPeerChannels(context.Background(), serverID)
		for _, channel := range last {
			if match(channel) {
				return channel
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("channel never appeared; stored: %+v", last)
	return store.PeerChannel{}
}

func revokeMember(t *testing.T, base, adminToken, external string) {
	t.Helper()
	request, _ := http.NewRequest(http.MethodDelete, base+"/v1/admin/members/"+external, nil)
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("revoke %s: %s", external, response.Status)
	}
}

package peer

import (
	"context"
	"os"
	"testing"
	"time"

	"chaski/internal/config"
	"chaski/internal/store/storetest"
	"chaski/internal/team"
	"chaski/internal/wiki"
)

// The matching Enterprise fixture is started by test/team/run.py.
func TestEnterpriseWorkspace(t *testing.T) {
	if os.Getenv("SMOKE_CHASKI") == "" {
		t.Skip("requires the Enterprise fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg := &config.Config{}
	cfg.Server.Managed = true
	cfg.LiteLLM.APIKey = "tok-smoke-member"
	cfg.Workspace.ConfigDir = t.TempDir()
	client := team.New(cfg)
	info := make(chan team.Info, 1)
	client.Start(ctx, func(i team.Info) { info <- i })
	var identity team.Info
	select {
	case identity = <-info:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if identity.Username != "smoke-member" || identity.ChatURL == "" {
		t.Fatal("missing team identity or chat URL")
	}
	st := storetest.New(t)
	const page = "eng/decision"
	if _, err := client.Write(ctx, page, "Discuss this", 0, team.Person); err != nil {
		t.Fatal(err)
	}
	w, err := wiki.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(ctx, cfg, st, &recordingLLM{}, w, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Shutdown()
	if err := mgr.JoinManaged(ctx, identity.ChatURL, identity.Username, client.ChatInvite); err != nil {
		t.Fatal(err)
	}
	servers, err := st.ListPeerServers(ctx)
	if err != nil || len(servers) != 1 {
		t.Fatalf("managed servers: %d, %v", len(servers), err)
	}
	server := servers[0]
	general, err := st.GetPeerChannelByRemote(ctx, server.ID, "general")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPeerChannelByRemote(ctx, server.ID, "engineering"); err != nil {
		t.Fatal(err)
	}
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-time.After(50 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	wait(func() bool {
		for _, m := range mgr.Members(server.ID) {
			if m.ID == server.MemberID && m.Verified {
				return true
			}
		}
		return false
	})
	for i, text := range []string{"Discuss this", "Reviewed reply"} {
		if err := mgr.SendHumanMessage(ctx, general.ID, text); err != nil {
			t.Fatal(err)
		}
		wait(func() bool {
			msgs, err := st.ListPeerMessagesWithSource(ctx, general.ID, 1, 1)
			if err != nil {
				t.Fatal(err)
			}
			return len(msgs) == i+1 && msgs[0].Body == "Discuss this" && msgs[i].Body == text && msgs[i].IsSelf
		})
	}
	linked, err := st.ListPeerMessagesWithSource(ctx, general.ID, 1, 1)
	if err != nil || len(linked) != 2 {
		t.Fatalf("source lookup: %v", err)
	}
	current, err := client.Read(ctx, page)
	if err != nil {
		t.Fatal(err)
	}
	content := current.Content + "\n\n" + linked[1].Body
	if _, err := client.Write(ctx, page, content, current.Version, team.Person); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Write(ctx, page, "stale", current.Version, team.Person); err == nil {
		t.Fatal("stale wiki update accepted")
	}
	if saved, err := client.Read(ctx, page); err != nil || saved.Content != content {
		t.Fatalf("wiki review did not persist: %v", err)
	}
}

package peer

import (
	"context"
	"testing"

	"chaski/internal/store"
)

func TestAnswerThatCannotBeSentKeepsTheRequestOpen(t *testing.T) {
	relay := newFakeRelay()
	defer relay.close()
	mgr, st, srv := newReconnectManager(t, relay) // it is never started, so the server is out of reach
	ctx := context.Background()
	ch, err := st.UpsertPeerChannel(ctx, store.PeerChannel{ServerID: srv.ID, RemoteID: "general", Kind: "channel", Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := st.CreatePeerRequest(ctx, store.PeerRequest{ServerID: srv.ID, ChannelID: ch.ID, RequesterID: "bob", Question: "Which route?", CandidateSlugs: []string{"routes"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []ResolveInput{
		{Action: "reply_custom", CustomText: "River Trail"},
		{Action: "allow_once", CustomText: "River Trail"},
		{Action: "allow_once"},
		{Action: "allow_channel"},
	} {
		if err := mgr.ResolveRequest(ctx, req.ID, in); err == nil {
			t.Fatalf("%+v: an answer that was not sent is reported as sent", in)
		}
		got, err := st.GetPeerRequest(ctx, req.ID)
		if err != nil || got.Status != "pending" {
			t.Fatalf("%+v: status %q (%v), want pending", in, got.Status, err)
		}
	}
	if err := mgr.ResolveRequest(ctx, req.ID, ResolveInput{Action: "deny"}); err != nil {
		t.Fatalf("the request can no longer be answered: %v", err)
	}
}

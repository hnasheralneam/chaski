package peer

import (
	"testing"

	"chaski/internal/store"
)

func TestEachServerHasAnIdentityOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	id, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, b := id.at("wss://a.example"), id.at("wss://b.example")
	if a.PeerID() == b.PeerID() || a.PeerID() == id.PeerID() {
		t.Fatal("two servers share an identity")
	}
	again, err := LoadOrCreateIdentity(dir)
	if err != nil || again.at("wss://a.example").PeerID() != a.PeerID() {
		t.Fatalf("the identity changed after a restart (%v)", err)
	}
	if got := id.of(store.PeerServer{URL: "wss://a.example", MemberID: a.PeerID()}); got.PeerID() != a.PeerID() {
		t.Error("a new server does not get its own identity")
	}
	for _, known := range []string{id.PeerID(), ""} {
		if got := id.of(store.PeerServer{URL: "wss://a.example", MemberID: known}); got.PeerID() != id.PeerID() {
			t.Errorf("a server joined earlier (member %q) lost its identity", known)
		}
	}
}

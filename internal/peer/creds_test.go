package peer

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"chaski/internal/config"
)

func testIdentity(t *testing.T) Identity {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return Identity{Pub: pub, Priv: priv}
}

func TestSealAndOpenCredentialCard(t *testing.T) {
	alice := testIdentity(t)
	bob := testIdentity(t)
	eve := testIdentity(t)

	payload := CredentialPayload{
		Name: "staging-db",
		Note: "Read-only staging database",
		Fields: []config.CredentialField{
			{Name: "DB_URL", Value: "postgres://ro:supersecret@db.internal/app", Secret: true},
			{Name: "DB_HOST", Value: "db.internal", Secret: false},
		},
	}

	recipients := map[string]ed25519.PublicKey{
		alice.PeerID(): alice.Pub,
		bob.PeerID():   bob.Pub,
	}
	body, err := SealCredentialCard(payload, recipients)
	if err != nil {
		t.Fatalf("SealCredentialCard: %v", err)
	}
	if !IsCredentialBody(body) {
		t.Fatalf("expected credential prefix, got %q", body[:min(24, len(body))])
	}
	// Ensure no plaintext secret or name leaks into the wire body.
	for _, leak := range []string{"staging-db", "supersecret", "DB_URL", "db.internal"} {
		if strings.Contains(body, leak) {
			t.Fatalf("wire body leaked plaintext %q", leak)
		}
	}

	// Both Alice and Bob can decrypt.
	for _, who := range []struct {
		name string
		id   Identity
	}{
		{"alice", alice},
		{"bob", bob},
	} {
		got, count, err := OpenCredentialCard(body, who.id, who.id.PeerID())
		if err != nil {
			t.Fatalf("%s OpenCredentialCard: %v", who.name, err)
		}
		if count != 2 {
			t.Fatalf("%s count = %d, want 2", who.name, count)
		}
		if got.Name != payload.Name || got.Note != payload.Note || len(got.Fields) != 2 {
			t.Fatalf("%s got unexpected payload: %+v", who.name, got)
		}
		if got.Fields[0].Value != "postgres://ro:supersecret@db.internal/app" {
			t.Fatalf("%s decrypted wrong value: %q", who.name, got.Fields[0].Value)
		}
	}

	// Eve cannot decrypt.
	if _, _, err := OpenCredentialCard(body, eve, eve.PeerID()); err == nil {
		t.Fatal("expected non-recipient Eve to fail decryption")
	}

	// Bob cannot impersonate Alice's slot with his private key.
	if _, _, err := OpenCredentialCard(body, bob, alice.PeerID()); err == nil {
		t.Fatal("expected wrong private key to fail decryption")
	}
}

func TestSealCredentialCardValidation(t *testing.T) {
	alice := testIdentity(t)
	_, err := SealCredentialCard(CredentialPayload{
		Name:   "Bad Name",
		Fields: []config.CredentialField{{Name: "TOKEN", Value: "abc", Secret: true}},
	}, map[string]ed25519.PublicKey{alice.PeerID(): alice.Pub})
	if err == nil {
		t.Fatal("expected invalid credential name error")
	}
}

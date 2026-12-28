package peer

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"chaski/internal/store"

	"github.com/hnasheralneam/chaski-relay/proto"
)

type Identity struct {
	Pub  ed25519.PublicKey
	Priv ed25519.PrivateKey
}

func LoadOrCreateIdentity(configDir string) (Identity, error) {
	p := filepath.Join(configDir, "peer_identity.key")
	raw, err := os.ReadFile(p)
	if err == nil {
		b, err := proto.DecodeKey(strings.TrimSpace(string(raw)))
		if err != nil || len(b) != ed25519.PrivateKeySize {
			return Identity{}, errors.New("corrupt peer_identity.key")
		}
		priv := ed25519.PrivateKey(b)
		return Identity{Pub: priv.Public().(ed25519.PublicKey), Priv: priv}, nil
	}
	if !os.IsNotExist(err) {
		return Identity{}, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return Identity{}, err
	}
	if err := os.WriteFile(p, []byte(proto.EncodeKey(priv)+"\n"), 0o600); err != nil {
		return Identity{}, err
	}
	return Identity{Pub: pub, Priv: priv}, nil
}

// at returns the identity for one server, which is known by the address it is reached at. A server passes on whatever
// challenge it likes, another server's included. With a key of its own for each address, an answer to it is of no use
// anywhere else.
func (id Identity) at(address string) Identity {
	seed, err := hkdf.Key(sha256.New, id.Priv.Seed(), nil, "chaski peer identity|"+address, ed25519.SeedSize)
	if err != nil {
		panic(err) // only for a key length that is out of range
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return Identity{Pub: priv.Public().(ed25519.PublicKey), Priv: priv}
}

// of returns the identity a known server has for this user. Servers joined before each had its own know the shared one.
func (id Identity) of(srv store.PeerServer) Identity {
	if own := id.at(srv.URL); srv.MemberID == own.PeerID() {
		return own
	}
	return id
}

func (id Identity) PeerID() string { return proto.PeerID(id.Pub) }

func (id Identity) SignChallenge(nonce, serverFingerprint string) string {
	return proto.EncodeKey(ed25519.Sign(id.Priv, proto.ChallengePayload(nonce, serverFingerprint)))
}

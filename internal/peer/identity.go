package peer

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"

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

func (id Identity) PeerID() string { return proto.PeerID(id.Pub) }

func (id Identity) SignChallenge(nonce, serverFingerprint string) string {
	return proto.EncodeKey(ed25519.Sign(id.Priv, proto.ChallengePayload(nonce, serverFingerprint)))
}

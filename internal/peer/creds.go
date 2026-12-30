package peer

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/hnasheralneam/chaski-relay/proto"
)

const (
	// CredentialPrefix marks a peer message body as an end-to-end encrypted credential card.
	// The relay stores and forwards only opaque ciphertext.
	CredentialPrefix = "chaski-cred-v1:"
	credAAD          = "chaski-cred-v1"
	credWrapInfoBase = "chaski-cred-wrap-v1|"
)

// CredentialPayload is the decrypted contents of a shared credential card.
type CredentialPayload struct {
	Name   string                   `json:"name"`
	Note   string                   `json:"note,omitempty"`
	Fields []config.CredentialField `json:"fields"`
}

// CredentialSummary is the safe, value-free metadata exposed to the web UI for a credential card message.
type CredentialSummary struct {
	Name       string   `json:"name,omitempty"`
	Note       string   `json:"note,omitempty"`
	FieldNames []string `json:"field_names,omitempty"`
	CanDecrypt bool     `json:"can_decrypt"`
	Saved      bool     `json:"saved,omitempty"`
	Recipients int      `json:"recipients"`
}

type credEnvelope struct {
	V     int               `json:"v"`
	Eph   string            `json:"eph"`
	Nonce string            `json:"nonce"`
	CT    string            `json:"ct"`
	Keys  map[string]string `json:"keys"`
}

var (
	curve25519P = func() *big.Int {
		p := new(big.Int).Lsh(big.NewInt(1), 255)
		return p.Sub(p, big.NewInt(19))
	}()
	errNotCredentialCard  = errors.New("message is not a credential card")
	errNotCredRecipient   = errors.New("you are not a recipient of this encrypted credential")
	errMissingMemberKeys  = errors.New("some channel members are missing public keys; update the relay server to share encrypted credentials")
)

// IsCredentialBody reports whether a peer message body carries an encrypted credential card.
func IsCredentialBody(body string) bool {
	return strings.HasPrefix(body, CredentialPrefix)
}

// ed25519PrivToX25519 converts an Ed25519 private key to its corresponding X25519 private key.
func ed25519PrivToX25519(priv ed25519.PrivateKey) (*ecdh.PrivateKey, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid ed25519 private key length")
	}
	h := sha512.Sum512(priv.Seed())
	h[0] &= 248
	h[31] &= 127
	h[31] |= 64
	return ecdh.X25519().NewPrivateKey(h[:32])
}

// ed25519PubToX25519 converts an Ed25519 public key to its corresponding Montgomery (X25519) public key
// using the birational map u = (1 + y) / (1 - y) mod (2^255 - 19).
func ed25519PubToX25519(pub ed25519.PublicKey) (*ecdh.PublicKey, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key length")
	}
	var le [32]byte
	copy(le[:], pub)
	le[31] &= 0x7f // strip sign bit of x
	var be [32]byte
	for i := range 32 {
		be[i] = le[31-i]
	}
	y := new(big.Int).SetBytes(be[:])
	one := big.NewInt(1)
	num := new(big.Int).Add(one, y)
	num.Mod(num, curve25519P)
	den := new(big.Int).Sub(one, y)
	den.Mod(den, curve25519P)
	inv := new(big.Int).ModInverse(den, curve25519P)
	if inv == nil {
		return nil, errors.New("invalid ed25519 public key point")
	}
	u := new(big.Int).Mul(num, inv)
	u.Mod(u, curve25519P)

	uBE := u.Bytes()
	var uLE [32]byte
	for i := range uBE {
		uLE[i] = uBE[len(uBE)-1-i]
	}
	return ecdh.X25519().NewPublicKey(uLE[:])
}

func validateCredentialPayload(p CredentialPayload) (CredentialPayload, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Note = strings.TrimSpace(p.Note)
	if len([]rune(p.Note)) > 500 {
		return p, errors.New("note must be 500 characters or fewer")
	}
	var names []string
	for i := range p.Fields {
		p.Fields[i].Name = strings.TrimSpace(p.Fields[i].Name)
		if p.Fields[i].Value == "" {
			return p, fmt.Errorf("%s is empty", p.Fields[i].Name)
		}
		if strings.ContainsAny(p.Fields[i].Value, "\x00\r\n") {
			return p, fmt.Errorf("%s must be a single line", p.Fields[i].Name)
		}
		names = append(names, p.Fields[i].Name)
	}
	if err := config.CheckCredentialNames(p.Name, names); err != nil {
		return p, err
	}
	return p, nil
}

// SealCredentialCard encrypts payload to the given recipient member ID -> Ed25519 public key map.
// Returns a wire-ready message body prefixed with CredentialPrefix.
func SealCredentialCard(payload CredentialPayload, recipients map[string]ed25519.PublicKey) (string, error) {
	payload, err := validateCredentialPayload(payload)
	if err != nil {
		return "", err
	}
	if len(recipients) == 0 {
		return "", errors.New("no recipients available in this channel")
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	cek := make([]byte, 32)
	if _, err := rand.Read(cek); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, plain, []byte(credAAD))

	ephPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	ephPub := ephPriv.PublicKey().Bytes()

	wrapped := make(map[string]string, len(recipients))
	for id, edPub := range recipients {
		xPub, err := ed25519PubToX25519(edPub)
		if err != nil {
			return "", fmt.Errorf("recipient %s key: %w", id, err)
		}
		shared, err := ephPriv.ECDH(xPub)
		if err != nil {
			return "", fmt.Errorf("recipient %s agreement: %w", id, err)
		}
		info := credWrapInfoBase + id
		wrapKey, err := hkdf.Key(sha256.New, shared, ephPub, info, 32)
		if err != nil {
			return "", err
		}
		wb, err := aes.NewCipher(wrapKey)
		if err != nil {
			return "", err
		}
		wgcm, err := cipher.NewGCM(wb)
		if err != nil {
			return "", err
		}
		wnonce := make([]byte, wgcm.NonceSize())
		if _, err := rand.Read(wnonce); err != nil {
			return "", err
		}
		wct := wgcm.Seal(wnonce, wnonce, cek, []byte(info))
		wrapped[id] = base64.RawURLEncoding.EncodeToString(wct)
	}

	env := credEnvelope{
		V:     1,
		Eph:   base64.RawURLEncoding.EncodeToString(ephPub),
		Nonce: base64.RawURLEncoding.EncodeToString(nonce),
		CT:    base64.RawURLEncoding.EncodeToString(ct),
		Keys:  wrapped,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	body := CredentialPrefix + string(raw)
	if len(body) > proto.MaxBodyBytes {
		return "", fmt.Errorf("encrypted credential exceeds %d bytes (too many fields or recipients)", proto.MaxBodyBytes)
	}
	return body, nil
}

// OpenCredentialCard decrypts an encrypted credential card body for memberID using id.
func OpenCredentialCard(body string, id Identity, memberID string) (CredentialPayload, int, error) {
	if !IsCredentialBody(body) {
		return CredentialPayload{}, 0, errNotCredentialCard
	}
	var env credEnvelope
	if err := json.Unmarshal([]byte(strings.TrimPrefix(body, CredentialPrefix)), &env); err != nil {
		return CredentialPayload{}, 0, errors.New("corrupt credential envelope")
	}
	if env.V != 1 {
		return CredentialPayload{}, 0, fmt.Errorf("unsupported credential card version %d", env.V)
	}
	recipientCount := len(env.Keys)
	wrappedB64, ok := env.Keys[memberID]
	if !ok {
		return CredentialPayload{}, recipientCount, errNotCredRecipient
	}
	ephBytes, err := base64.RawURLEncoding.DecodeString(env.Eph)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("corrupt ephemeral key")
	}
	ephPub, err := ecdh.X25519().NewPublicKey(ephBytes)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("invalid ephemeral key")
	}
	xPriv, err := ed25519PrivToX25519(id.Priv)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	shared, err := xPriv.ECDH(ephPub)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("key agreement failed")
	}
	info := credWrapInfoBase + memberID
	wrapKey, err := hkdf.Key(sha256.New, shared, ephBytes, info, 32)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	wRaw, err := base64.RawURLEncoding.DecodeString(wrappedB64)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("corrupt wrapped key")
	}
	wb, err := aes.NewCipher(wrapKey)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	wgcm, err := cipher.NewGCM(wb)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	if len(wRaw) < wgcm.NonceSize() {
		return CredentialPayload{}, recipientCount, errors.New("truncated wrapped key")
	}
	cek, err := wgcm.Open(nil, wRaw[:wgcm.NonceSize()], wRaw[wgcm.NonceSize():], []byte(info))
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("could not decrypt credential key")
	}
	nonce, err := base64.RawURLEncoding.DecodeString(env.Nonce)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("corrupt credential nonce")
	}
	ct, err := base64.RawURLEncoding.DecodeString(env.CT)
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("corrupt credential ciphertext")
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return CredentialPayload{}, recipientCount, err
	}
	plain, err := gcm.Open(nil, nonce, ct, []byte(credAAD))
	if err != nil {
		return CredentialPayload{}, recipientCount, errors.New("could not decrypt credential payload")
	}
	var payload CredentialPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return CredentialPayload{}, recipientCount, errors.New("corrupt credential payload")
	}
	return payload, recipientCount, nil
}

// ChannelRecipients returns the Ed25519 public keys for every member allowed in ch (including self).
func (m *Manager) ChannelRecipients(ctx context.Context, srv store.PeerServer, ch store.PeerChannel) (map[string]ed25519.PublicKey, error) {
	members := m.Members(srv.ID)
	selfID := m.identity.of(srv)
	out := map[string]ed25519.PublicKey{
		selfID.PeerID(): selfID.Pub,
	}
	missingKey := false
	for _, mem := range members {
		if ch.Kind == "dm" {
			if mem.ID != ch.PeerMemberID && mem.ID != srv.MemberID {
				continue
			}
		} else if ch.RoleScope != "" {
			if mem.Role != "admin" && !slices.Contains(mem.Roles, ch.RoleScope) && mem.ID != srv.MemberID {
				continue
			}
		}
		if mem.ID == selfID.PeerID() {
			continue
		}
		if mem.PubKey == "" {
			missingKey = true
			continue
		}
		raw, err := proto.DecodeKey(mem.PubKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			missingKey = true
			continue
		}
		out[mem.ID] = ed25519.PublicKey(raw)
	}
	if missingKey {
		return nil, errMissingMemberKeys
	}
	if ch.Kind == "dm" && ch.PeerMemberID != "" && ch.PeerMemberID != selfID.PeerID() {
		if _, ok := out[ch.PeerMemberID]; !ok {
			return nil, errors.New("DM recipient is not in the server member list or is missing a public key")
		}
	}
	return out, nil
}

// SendCredentialCard encrypts payload for all current members of channelID and sends it as an opaque message.
func (m *Manager) SendCredentialCard(ctx context.Context, channelID uuid.UUID, payload CredentialPayload) error {
	ch, err := m.store.GetPeerChannel(ctx, channelID)
	if err != nil {
		return err
	}
	srv, err := m.store.GetPeerServer(ctx, ch.ServerID)
	if err != nil {
		return err
	}
	recipients, err := m.ChannelRecipients(ctx, srv, ch)
	if err != nil {
		return err
	}
	body, err := SealCredentialCard(payload, recipients)
	if err != nil {
		return err
	}
	return m.SendFrame(ch.ServerID, proto.Frame{
		Type: proto.FrameMessageSend, ChannelID: ch.RemoteID, SenderType: "human", Body: body, HopCount: 0,
	})
}

// SummarizeCredentialMessage returns safe, value-free metadata for a credential card message.
// Returns nil if body is not a credential card.
func (m *Manager) SummarizeCredentialMessage(srv store.PeerServer, body string, savedNames map[string]bool) *CredentialSummary {
	if !IsCredentialBody(body) {
		return nil
	}
	payload, count, err := OpenCredentialCard(body, m.identity.of(srv), srv.MemberID)
	if err != nil {
		return &CredentialSummary{
			CanDecrypt: false,
			Recipients: count,
		}
	}
	fields := make([]string, 0, len(payload.Fields))
	for _, f := range payload.Fields {
		fields = append(fields, f.Name)
	}
	return &CredentialSummary{
		Name:       payload.Name,
		Note:       payload.Note,
		FieldNames: fields,
		CanDecrypt: true,
		Saved:      savedNames[payload.Name],
		Recipients: count,
	}
}

// DecryptCredentialMessage decrypts a stored credential card message for the local user.
func (m *Manager) DecryptCredentialMessage(srv store.PeerServer, body string) (CredentialPayload, error) {
	payload, _, err := OpenCredentialCard(body, m.identity.of(srv), srv.MemberID)
	return payload, err
}

// keep bytes referenced only if needed by future binary envelopes
var _ = bytes.Equal

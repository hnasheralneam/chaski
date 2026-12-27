package peer

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"
)

const ProtocolVersion = 1

func PeerID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return base64.RawURLEncoding.EncodeToString(sum[:])[:16]
}

func ChallengePayload(nonce, serverFingerprint string) []byte {
	return []byte(nonce + "|" + serverFingerprint)
}

func encodeKey(b []byte) string          { return base64.RawURLEncoding.EncodeToString(b) }
func decodeKey(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

// ParseInviteURI parses chaski://host[:port]?invite=<code>, wss://..., or ws://...
// and returns the normalized base URL (ws:// or wss://) and invite code.
func ParseInviteURI(raw string) (baseURL, inviteCode string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", errors.New("invite URL is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "chaski://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", errors.New("invalid invite URL")
	}
	inviteCode = u.Query().Get("invite")
	scheme := u.Scheme
	switch scheme {
	case "chaski", "https", "wss":
		host := u.Hostname()
		if scheme == "chaski" && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
			scheme = "ws"
		} else {
			scheme = "wss"
		}
	case "http", "ws":
		scheme = "ws"
	default:
		return "", "", errors.New("unsupported URL scheme: " + scheme)
	}
	clean := &url.URL{Scheme: scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}
	return clean.String(), inviteCode, nil
}

func wsToHTTP(wsURL string) string {
	if strings.HasPrefix(wsURL, "wss://") {
		return "https://" + strings.TrimPrefix(wsURL, "wss://")
	}
	return "http://" + strings.TrimPrefix(wsURL, "ws://")
}

// Wire types matching chaski-relay/PROTOCOL.md (v1).
type wireFrame struct {
	Type string `json:"type"`

	Protocol          int           `json:"protocol,omitempty"`
	PubKey            string        `json:"pub_key,omitempty"`
	DisplayName       string        `json:"display_name,omitempty"`
	InviteCode        string        `json:"invite_code,omitempty"`
	Nonce             string        `json:"nonce,omitempty"`
	Signature         string        `json:"signature,omitempty"`
	ServerID          string        `json:"server_id,omitempty"`
	ServerName        string        `json:"server_name,omitempty"`
	ServerFingerprint string        `json:"server_fingerprint,omitempty"`
	MemberID          string        `json:"member_id,omitempty"`
	SessionToken      string        `json:"session_token,omitempty"`
	Channels          []wireChannel `json:"channels,omitempty"`
	Members           []wireMember  `json:"members,omitempty"`

	ChannelID   string           `json:"channel_id,omitempty"`
	SenderType  string           `json:"sender_type,omitempty"`
	SenderName  string           `json:"sender_name,omitempty"`
	Body        string           `json:"body,omitempty"`
	Attachments []wireAttachment `json:"attachments,omitempty"`
	ReplyTo     int64            `json:"reply_to,omitempty"`
	HopCount    int              `json:"hop_count,omitempty"`
	Name        string           `json:"name,omitempty"`
	PeerID      string           `json:"peer_id,omitempty"`
	Seq         int64            `json:"seq,omitempty"`
	Active      bool             `json:"active,omitempty"`
	Online      bool             `json:"online,omitempty"`
	Message     *wireMessage     `json:"message,omitempty"`
	Channel     *wireChannel     `json:"channel,omitempty"`
	Member      *wireMember      `json:"member,omitempty"`

	Code       string `json:"code,omitempty"`
	ErrMessage string `json:"error,omitempty"`
}

type wireAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type wireChannel struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	RoleScope   string `json:"role_scope,omitempty"`
	PeerID      string `json:"peer_id,omitempty"`
	PeerName    string `json:"peer_name,omitempty"`
	LastSeq     int64  `json:"last_seq,omitempty"`
	LastReadSeq int64  `json:"last_read_seq,omitempty"`
	UnreadCount int    `json:"unread_count,omitempty"`
}

type wireMember struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Role        string   `json:"role"`
	Online      bool     `json:"online,omitempty"`
	Verified    bool     `json:"verified,omitempty"`
	Roles       []string `json:"roles,omitempty"`
}

type wireMessage struct {
	Seq         int64            `json:"seq"`
	ChannelID   string           `json:"channel_id"`
	SenderID    string           `json:"sender_id"`
	SenderName  string           `json:"sender_name"`
	SenderType  string           `json:"sender_type"`
	Body        string           `json:"body"`
	Attachments []wireAttachment `json:"attachments,omitempty"`
	ReplyTo     int64            `json:"reply_to,omitempty"`
	HopCount    int              `json:"hop_count"`
	CreatedAt   time.Time        `json:"created_at"`
}

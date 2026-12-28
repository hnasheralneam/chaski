package discord

import (
	"bytes"
	"strings"
	"sync"
	"time"

	"chaski/internal/store"

	"github.com/bwmarrin/discordgo"
)

const (
	editInterval  = time.Second
	rolloverLimit = 1900
	fileThreshold = 6000
)

type Messenger interface {
	Send(channelID, content string) (string, error)
	Edit(channelID, messageID, content string) error
	SendFile(channelID, filename, content string) error
}

type discordMessenger struct {
	dg *discordgo.Session
}

func (m *discordMessenger) Send(channelID, content string) (string, error) {
	// Text from a model or a web page must not be able to notify a whole server.
	msg, err := m.dg.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{Content: content, AllowedMentions: &discordgo.MessageAllowedMentions{}})
	if err != nil {
		return "", err
	}
	return msg.ID, nil
}

func (m *discordMessenger) Edit(channelID, messageID, content string) error {
	_, err := m.dg.ChannelMessageEdit(channelID, messageID, content)
	return err
}

func (m *discordMessenger) SendFile(channelID, filename, content string) error {
	_, err := m.dg.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content: "Response attached as markdown.",
		Files: []*discordgo.File{
			{Name: filename, ContentType: "text/markdown", Reader: bytes.NewBufferString(content)},
		},
	})
	return err
}

// StreamEditor buffers streaming deltas and edits a Discord message at most once per second,
// rolling over cleanly near 1900 chars or attaching a .md file for massive outputs.
type StreamEditor struct {
	mu        sync.Mutex
	msg       Messenger
	channelID string
	msgID     string
	sentAny   bool
	buf       strings.Builder
	full      strings.Builder
	lastFlush time.Time
}

func NewStreamEditor(m Messenger, channelID string) *StreamEditor {
	return &StreamEditor{msg: m, channelID: channelID}
}

func (e *StreamEditor) Append(delta string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.buf.WriteString(delta)
	e.full.WriteString(delta)

	if e.buf.Len() >= rolloverLimit {
		e.flushLocked(true)
		return
	}
	if time.Since(e.lastFlush) >= editInterval {
		e.flushLocked(false)
	}
}

func (e *StreamEditor) Finish() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.full.Len() >= fileThreshold && !e.sentAny {
		_ = e.msg.SendFile(e.channelID, "response.md", e.full.String())
		e.sentAny = true
		e.buf.Reset()
		return
	}
	e.flushLocked(false)
}

func (e *StreamEditor) flushLocked(rollover bool) {
	raw := e.buf.String()
	if strings.TrimSpace(raw) == "" {
		return
	}
	for len(raw) > rolloverLimit {
		chunk := store.Truncate(raw, rolloverLimit)
		raw = raw[len(chunk):]
		if e.msgID == "" {
			if _, err := e.msg.Send(e.channelID, chunk); err == nil {
				e.sentAny = true
			}
		} else {
			_ = e.msg.Edit(e.channelID, e.msgID, chunk)
			e.msgID = ""
		}
	}
	if rollover {
		e.buf.Reset()
		e.buf.WriteString(raw)
		e.lastFlush = time.Now()
		return
	}
	if strings.TrimSpace(raw) == "" {
		e.buf.Reset()
		return
	}
	if e.msgID == "" {
		if id, err := e.msg.Send(e.channelID, raw); err == nil {
			e.msgID = id
			e.sentAny = true
		}
	} else {
		_ = e.msg.Edit(e.channelID, e.msgID, raw)
	}
	e.lastFlush = time.Now()
}

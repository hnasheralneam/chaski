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
	if e.full.Len() >= fileThreshold && e.msgID == "" {
		_ = e.msg.SendFile(e.channelID, "response.md", e.full.String())
		e.buf.Reset()
		return
	}
	e.flushLocked(false)
}

func (e *StreamEditor) flushLocked(rollover bool) {
	text := strings.TrimSpace(e.buf.String())
	if text == "" {
		return
	}
	for len(text) > rolloverLimit {
		chunk := store.Truncate(text, rolloverLimit)
		text = text[len(chunk):]
		if e.msgID == "" {
			_, _ = e.msg.Send(e.channelID, chunk)
		} else {
			_ = e.msg.Edit(e.channelID, e.msgID, chunk)
			e.msgID = ""
		}
	}
	if e.msgID == "" {
		if id, err := e.msg.Send(e.channelID, text); err == nil {
			e.msgID = id
		}
	} else {
		_ = e.msg.Edit(e.channelID, e.msgID, text)
	}
	e.lastFlush = time.Now()
	if rollover {
		e.msgID = ""
		e.buf.Reset()
	}
}

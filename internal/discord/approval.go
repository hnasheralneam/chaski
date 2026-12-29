package discord

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"chaski/internal/agent"
	"chaski/internal/store"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)

const maxAttachment = 16 << 20

type messageRef struct{ channel, id string }

// showApproval posts a request with buttons in the session's thread, and closes it once it is answered anywhere.
func (b *Bridge) showApproval(ctx context.Context, req *agent.Approval, status string) {
	if req.IsQuestion() {
		b.showQuestion(ctx, req, status)
		return
	}
	if status != "waiting" {
		b.mu.Lock()
		ref, ok := b.asked[req.ID]
		delete(b.asked, req.ID)
		b.mu.Unlock()
		if ok {
			_, _ = b.dg.ChannelMessageEditComplex(&discordgo.MessageEdit{
				Channel: ref.channel, ID: ref.id, Content: ptr(approvalText(req) + "\n" + decisionLabel(status)), Components: &[]discordgo.MessageComponent{},
			})
		}
		return
	}
	sess, err := b.store.GetSessionMeta(ctx, req.RootID)
	if err != nil || sess.DiscordThreadID == nil {
		return
	}
	button := func(label, decision string, style discordgo.ButtonStyle) discordgo.Button {
		return discordgo.Button{Label: label, Style: style, CustomID: "approval:" + req.ID.String() + ":" + decision}
	}
	msg, err := b.dg.ChannelMessageSendComplex(*sess.DiscordThreadID, &discordgo.MessageSend{
		Content: approvalText(req),
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			button("Allow once", agent.DecisionAllow, discordgo.PrimaryButton),
			button("Allow for this session", agent.DecisionSession, discordgo.SecondaryButton),
			button("Decline", agent.DecisionDeny, discordgo.DangerButton),
		}}},
	})
	if err != nil {
		log.Printf("discord: post approval: %v", err)
		return
	}
	b.mu.Lock()
	b.asked[req.ID] = messageRef{msg.ChannelID, msg.ID}
	b.mu.Unlock()
}

func approvalText(req *agent.Approval) string {
	text := fmt.Sprintf("**Approval needed:** %s (%s)", req.Reason, req.Tool)
	if req.Explanation != "" {
		text += "\nChaski says: " + req.Explanation
	}
	if req.Description != "" {
		text += "\nIts server says: " + req.Description
	}
	if req.Subject == "" {
		return text + "\nCalled without any arguments."
	}
	subject := strings.ReplaceAll(store.Truncate(req.Subject, 1200), "```", "'''")
	return text + "\n```\n" + subject + "\n```"
}

func decisionLabel(status string) string {
	switch status {
	case agent.DecisionAllow:
		return "Allowed once."
	case agent.DecisionSession:
		return "Allowed for this session."
	case agent.DecisionAlways:
		return "Always allowed."
	case agent.DecisionDeny:
		return "Declined."
	}
	return "No longer needed."
}

// onApprovalButton accepts answers only from the configured channel's threads, like every other command.
func (b *Bridge) onApprovalButton(s *discordgo.Session, i *discordgo.InteractionCreate) {
	parts := strings.Split(i.MessageComponentData().CustomID, ":")
	if len(parts) != 3 || parts[0] != "approval" {
		return
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return
	}
	b.mu.Lock()
	ref, ok := b.asked[id]
	b.mu.Unlock()
	reply := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
	if i.GuildID == "" || !ok || ref.channel != i.ChannelID || b.agent.Decide(id, parts[2], "", agent.SourceDiscord) != nil {
		reply = &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{
			Content: "This request is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral,
		}}
	}
	_ = s.InteractionRespond(i.Interaction, reply)
}

// receive downloads a message's attachments. Files that cannot be fetched are reported in the thread.
func (b *Bridge) receive(ctx context.Context, m *discordgo.MessageCreate) []store.Attachment {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out []store.Attachment
	for _, a := range m.Attachments {
		at, err := b.download(ctx, a)
		if err != nil {
			log.Printf("discord: attachment %s: %v", a.Filename, err)
			_, _ = b.msg.Send(m.ChannelID, "Could not read the attachment "+a.Filename+".")
			continue
		}
		out = append(out, at)
	}
	return out
}

func (b *Bridge) download(ctx context.Context, a *discordgo.MessageAttachment) (store.Attachment, error) {
	if a.Size > maxAttachment {
		return store.Attachment{}, fmt.Errorf("larger than %d MB", maxAttachment>>20)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return store.Attachment{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return store.Attachment{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return store.Attachment{}, fmt.Errorf("status %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachment))
	if err != nil {
		return store.Attachment{}, err
	}
	return b.blobs.Receive(ctx, data, a.Filename)
}

func ptr[T any](v T) *T { return &v }

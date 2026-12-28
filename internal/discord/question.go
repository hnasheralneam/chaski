package discord

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	"chaski/internal/agent"
	"chaski/internal/store"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
)

type discordQuestion struct {
	ref      messageRef
	req      *agent.Approval
	selected map[int]map[int]bool // prompt index -> choice index -> selected
}

func (b *Bridge) showQuestion(ctx context.Context, req *agent.Approval, status string) {
	if status != "waiting" {
		b.mu.Lock()
		dq, ok := b.questions[req.ID]
		delete(b.questions, req.ID)
		var content string
		var ref messageRef
		if ok {
			ref = dq.ref
			content = questionText(req, dq.selected) + "\n" + questionStatusLabel(status)
		}
		b.mu.Unlock()
		if ok {
			_, _ = b.dg.ChannelMessageEditComplex(&discordgo.MessageEdit{
				Channel:    ref.channel,
				ID:         ref.id,
				Content:    ptr(content),
				Components: &[]discordgo.MessageComponent{},
			})
		}
		return
	}
	sess, err := b.store.GetSessionMeta(ctx, req.RootID)
	if err != nil || sess.DiscordThreadID == nil {
		return
	}
	dq := &discordQuestion{req: req, selected: make(map[int]map[int]bool)}
	msg, err := b.dg.ChannelMessageSendComplex(*sess.DiscordThreadID, &discordgo.MessageSend{
		Content:    questionText(req, dq.selected),
		Components: questionComponents(req, dq.selected),
	})
	if err != nil {
		log.Printf("discord: post question: %v", err)
		return
	}
	dq.ref = messageRef{msg.ChannelID, msg.ID}
	b.mu.Lock()
	b.questions[req.ID] = dq
	b.mu.Unlock()
}

func questionText(req *agent.Approval, selected map[int]map[int]bool) string {
	var b strings.Builder
	b.WriteString("**Question from Chaski:**")
	for qi, q := range req.Questions {
		b.WriteString("\n")
		if len(req.Questions) > 1 {
			fmt.Fprintf(&b, "%d. ", qi+1)
		}
		b.WriteString(q.Question)
		if q.MultiSelect && len(q.Choices) > 0 {
			b.WriteString(" *(select one or more)*")
		}
		if len(q.Choices) > 0 {
			for ci, c := range q.Choices {
				mark := "•"
				if selected[qi][ci] {
					mark = "✓"
				}
				fmt.Fprintf(&b, "\n%s %s", mark, c)
			}
		}
	}
	b.WriteString("\n*Use the buttons below or reply in this thread with a custom answer.*")
	return store.Truncate(b.String(), 1900)
}

func questionStatusLabel(status string) string {
	switch status {
	case agent.DecisionAnswer:
		return "Answered."
	case agent.DecisionDeny:
		return "Dismissed."
	}
	return "No longer needed."
}

func questionComponents(req *agent.Approval, selected map[int]map[int]bool) []discordgo.MessageComponent {
	var rows []discordgo.MessageComponent
	var cur []discordgo.MessageComponent
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, discordgo.ActionsRow{Components: cur})
			cur = nil
		}
	}

	// Reserve the last row (max 5 rows total in Discord) for controls.
	for qi, q := range req.Questions {
		for ci, choice := range q.Choices {
			if len(rows) >= 4 {
				break
			}
			label := store.Truncate(choice, 75)
			if len(req.Questions) > 1 {
				label = store.Truncate(fmt.Sprintf("%d: %s", qi+1, choice), 75)
			}
			style := discordgo.SecondaryButton
			if selected[qi][ci] {
				style = discordgo.PrimaryButton
			}
			cur = append(cur, discordgo.Button{
				Label:    label,
				Style:    style,
				CustomID: fmt.Sprintf("question:%s:c:%d:%d", req.ID.String(), qi, ci),
			})
			if len(cur) == 5 {
				flush()
			}
		}
	}
	flush()

	var controls []discordgo.MessageComponent
	needsSubmit := len(req.Questions) > 1 || (len(req.Questions) == 1 && req.Questions[0].MultiSelect && len(req.Questions[0].Choices) > 0)
	if needsSubmit {
		controls = append(controls, discordgo.Button{
			Label:    "Submit",
			Style:    discordgo.PrimaryButton,
			CustomID: "question:" + req.ID.String() + ":submit",
		})
	}
	controls = append(controls,
		discordgo.Button{
			Label:    "Write answer",
			Style:    discordgo.SecondaryButton,
			CustomID: "question:" + req.ID.String() + ":modal",
		},
		discordgo.Button{
			Label:    "Dismiss",
			Style:    discordgo.DangerButton,
			CustomID: "question:" + req.ID.String() + ":deny",
		},
	)
	rows = append(rows, discordgo.ActionsRow{Components: controls})
	return rows
}

func (b *Bridge) onQuestionButton(s *discordgo.Session, i *discordgo.InteractionCreate) {
	parts := strings.Split(i.MessageComponentData().CustomID, ":")
	if len(parts) < 3 || parts[0] != "question" {
		return
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return
	}
	b.mu.Lock()
	dq, ok := b.questions[id]
	b.mu.Unlock()
	if i.GuildID == "" || !ok || dq.ref.channel != i.ChannelID {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: "This question is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral},
		})
		return
	}

	action := parts[2]
	switch action {
	case "deny":
		reply := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
		if b.agent.Decide(id, agent.DecisionDeny, "", agent.SourceDiscord) != nil {
			reply = &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{
				Content: "This question is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral,
			}}
		}
		_ = s.InteractionRespond(i.Interaction, reply)
		return

	case "modal":
		var inputs []discordgo.MessageComponent
		for qi, q := range dq.req.Questions {
			if qi >= 5 {
				break
			}
			inputs = append(inputs, discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.TextInput{
					CustomID:    fmt.Sprintf("q:%d", qi),
					Label:       store.Truncate(q.Question, 45),
					Style:       discordgo.TextInputParagraph,
					Placeholder: "Type your answer...",
					Required:    len(dq.req.Questions) == 1,
				},
			}})
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseModal,
			Data: &discordgo.InteractionResponseData{
				CustomID:   "qmodal:" + id.String(),
				Title:      "Answer Chaski",
				Components: inputs,
			},
		})
		return

	case "submit":
		answers := b.collectQuestionAnswers(dq, nil)
		reply := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
		if b.agent.AnswerQuestion(id, answers, "", agent.SourceDiscord) != nil {
			reply = &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{
				Content: "This question is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral,
			}}
		}
		_ = s.InteractionRespond(i.Interaction, reply)
		return

	case "c":
		if len(parts) != 5 {
			return
		}
		qi, err1 := strconv.Atoi(parts[3])
		ci, err2 := strconv.Atoi(parts[4])
		if err1 != nil || err2 != nil || qi < 0 || qi >= len(dq.req.Questions) || ci < 0 || ci >= len(dq.req.Questions[qi].Choices) {
			return
		}
		prompt := dq.req.Questions[qi]
		// Single question + single-select submits right away on click.
		if len(dq.req.Questions) == 1 && !prompt.MultiSelect {
			answers := []agent.QuestionAnswer{{Question: prompt.Question, Selected: []string{prompt.Choices[ci]}}}
			reply := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
			if b.agent.AnswerQuestion(id, answers, "", agent.SourceDiscord) != nil {
				reply = &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{
					Content: "This question is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral,
				}}
			}
			_ = s.InteractionRespond(i.Interaction, reply)
			return
		}
		b.mu.Lock()
		if dq.selected[qi] == nil {
			dq.selected[qi] = make(map[int]bool)
		}
		if prompt.MultiSelect {
			dq.selected[qi][ci] = !dq.selected[qi][ci]
		} else {
			was := dq.selected[qi][ci]
			dq.selected[qi] = map[int]bool{}
			if !was {
				dq.selected[qi][ci] = true
			}
		}
		content := questionText(dq.req, dq.selected)
		components := questionComponents(dq.req, dq.selected)
		b.mu.Unlock()
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{Content: content, Components: components},
		})
	}
}

func (b *Bridge) onQuestionModal(s *discordgo.Session, i *discordgo.InteractionCreate) {
	idStr, ok := strings.CutPrefix(i.ModalSubmitData().CustomID, "qmodal:")
	if !ok {
		return
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return
	}
	b.mu.Lock()
	dq, exists := b.questions[id]
	b.mu.Unlock()
	if i.GuildID == "" || !exists || dq.ref.channel != i.ChannelID {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: "This question is no longer waiting for an answer.", Flags: discordgo.MessageFlagsEphemeral},
		})
		return
	}
	texts := make(map[int]string)
	for _, row := range i.ModalSubmitData().Components {
		ar, ok := row.(*discordgo.ActionsRow)
		if !ok {
			continue
		}
		for _, comp := range ar.Components {
			ti, ok := comp.(*discordgo.TextInput)
			if !ok {
				continue
			}
			if idxStr, ok := strings.CutPrefix(ti.CustomID, "q:"); ok {
				if qi, err := strconv.Atoi(idxStr); err == nil {
					texts[qi] = strings.TrimSpace(ti.Value)
				}
			}
		}
	}
	answers := b.collectQuestionAnswers(dq, texts)
	reply := "Answer sent."
	if b.agent.AnswerQuestion(id, answers, "", agent.SourceDiscord) != nil {
		reply = "This question is no longer waiting for an answer."
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: reply, Flags: discordgo.MessageFlagsEphemeral},
	})
}

func (b *Bridge) collectQuestionAnswers(dq *discordQuestion, texts map[int]string) []agent.QuestionAnswer {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]agent.QuestionAnswer, len(dq.req.Questions))
	for qi, q := range dq.req.Questions {
		var chosen []string
		for ci, choice := range q.Choices {
			if dq.selected[qi][ci] {
				chosen = append(chosen, choice)
			}
		}
		out[qi] = agent.QuestionAnswer{
			Question: q.Question,
			Selected: chosen,
			Text:     texts[qi],
		}
	}
	return out
}

// answerPendingQuestion delivers a thread reply as a free-form answer if this session is waiting on a question.
func (b *Bridge) answerPendingQuestion(sessionID uuid.UUID, channelID, text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	b.mu.Lock()
	var match *discordQuestion
	for _, dq := range b.questions {
		if dq.req.RootID == sessionID && dq.ref.channel == channelID {
			if match == nil || dq.req.CreatedAt.Before(match.req.CreatedAt) {
				match = dq
			}
		}
	}
	b.mu.Unlock()
	if match == nil {
		return false
	}
	var answers []agent.QuestionAnswer
	if len(match.req.Questions) == 1 {
		answers = []agent.QuestionAnswer{{Question: match.req.Questions[0].Question, Text: text}}
	}
	return b.agent.AnswerQuestion(match.req.ID, answers, text, agent.SourceDiscord) == nil
}

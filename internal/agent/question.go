package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

const questionTool = "question"

// QuestionPrompt is one structured prompt presented to the user by the question tool.
type QuestionPrompt struct {
	Question    string   `json:"question"`
	Choices     []string `json:"choices,omitempty"`
	MultiSelect bool     `json:"multi_select,omitempty"`
}

// QuestionAnswer is the user's answer to one QuestionPrompt.
type QuestionAnswer struct {
	Question string   `json:"question"`
	Selected []string `json:"selected,omitempty"`
	Text     string   `json:"text,omitempty"`
}

type questionArgs struct {
	Questions []QuestionPrompt `json:"questions"`
}

func (a *questionArgs) UnmarshalJSON(data []byte) error {
	var raw struct {
		Questions json.RawMessage `json:"questions"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.Questions) == 0 || string(raw.Questions) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw.Questions, &a.Questions); err == nil {
		return nil
	}
	var encoded string
	if err := json.Unmarshal(raw.Questions, &encoded); err == nil {
		return json.Unmarshal([]byte(encoded), &a.Questions)
	}
	return fmt.Errorf("questions must be a JSON array of prompt objects")
}

// IsQuestion reports whether this waiting request is a user question rather than a tool approval.
func (a *Approval) IsQuestion() bool {
	return a != nil && len(a.Questions) > 0
}

// AnswerQuestion submits answers for a waiting question request. The first answer wins.
func (m *Manager) AnswerQuestion(id uuid.UUID, answers []QuestionAnswer, note, source string) error {
	m.approvalMu.Lock()
	req := m.approvals[id]
	if req == nil {
		m.approvalMu.Unlock()
		return ErrApprovalGone
	}
	if !req.IsQuestion() {
		m.approvalMu.Unlock()
		return errors.New("this request is an approval, not a question")
	}
	delete(m.approvals, id)
	m.approvalMu.Unlock()
	req.answer <- approvalAnswer{decision: DecisionAnswer, answers: answers, note: note, source: source}
	return nil
}

func (m *Manager) runQuestionTool(ctx context.Context, ec tools.ExecContext, args questionArgs) (tools.Output, error) {
	prompts := normalizePrompts(args.Questions)
	if len(prompts) == 0 {
		return tools.Output{}, errors.New("questions must contain at least one non-empty question")
	}

	req := &Approval{Tool: questionTool, Reason: m.cfg.Redact(store.Truncate(prompts[0].Question, 500)), Questions: prompts}
	if len(prompts) > 1 {
		req.Subject = fmt.Sprintf("+%d more", len(prompts)-1)
	}
	answer, err := m.askUser(ctx, ec, req, "question", "Has a question: "+store.Truncate(req.Reason, 160))
	if err != nil {
		return tools.Output{}, err
	}
	switch answer.decision {
	case DecisionAnswer:
		return tools.Output{Text: FormatQuestionAnswers(prompts, answer.answers, answer.note)}, nil
	case DecisionDeny:
		if strings.TrimSpace(answer.note) != "" {
			return tools.Output{}, fmt.Errorf("the user dismissed the question and said: %s", strings.TrimSpace(answer.note))
		}
		return tools.Output{}, errors.New("the user dismissed the question without answering")
	}
	return tools.Output{}, ctx.Err()
}

func normalizePrompts(in []QuestionPrompt) []QuestionPrompt {
	var out []QuestionPrompt
	for _, q := range in {
		text := strings.TrimSpace(q.Question)
		if text == "" {
			continue
		}
		var choices []string
		for _, c := range q.Choices {
			if c = strings.TrimSpace(c); c != "" {
				choices = append(choices, c)
			}
		}
		out = append(out, QuestionPrompt{
			Question:    text,
			Choices:     choices,
			MultiSelect: q.MultiSelect,
		})
	}
	return out
}

// FormatQuestionAnswers formats structured and/or free-form answers into a clear tool result.
func FormatQuestionAnswers(prompts []QuestionPrompt, answers []QuestionAnswer, note string) string {
	note = strings.TrimSpace(note)
	if len(answers) == 0 {
		if len(prompts) == 1 {
			return fmt.Sprintf("Q: %s\nA: %s", prompts[0].Question, cmp.Or(note, "(no answer)"))
		}
		if note != "" {
			return "User answer: " + note
		}
		return "(no answer)"
	}

	var b strings.Builder
	for i, p := range prompts {
		if i > 0 {
			b.WriteString("\n\n")
		}
		var ans QuestionAnswer
		if i < len(answers) {
			ans = answers[i]
		}
		for _, candidate := range answers {
			if strings.TrimSpace(candidate.Question) == p.Question {
				ans = candidate
				break
			}
		}
		var parts []string
		for _, s := range ans.Selected {
			if s = strings.TrimSpace(s); s != "" {
				parts = append(parts, s)
			}
		}
		if t := strings.TrimSpace(ans.Text); t != "" {
			parts = append(parts, t)
		}
		fmt.Fprintf(&b, "Q: %s\nA: %s", p.Question, cmp.Or(strings.Join(parts, "; "), "(no answer)"))
	}
	if note != "" {
		b.WriteString("\n\nNote: " + note)
	}
	return b.String()
}

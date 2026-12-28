package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/tools"

	"github.com/google/uuid"
)

const (
	// goalRounds is how many rounds a goal gets before it pauses for the user; resuming grants as many again.
	goalRounds = 50
	// goalStuckLimit pauses a goal when the model gives the same non-empty answer this many rounds in a row without calling goal.
	goalStuckLimit = 3
	// goalWait is how long the next round waits for background work. That work wakes the session when it ends, but
	// something like a development server never does.
	goalWait = 5 * time.Minute

	goalTool = "goal"
)

// goalPrompt follows the objective in every round. People see only the objective.
const goalPrompt = "[The user set this goal. You get one round after another until it is reached, and nobody reads along in between. " +
	"Go on from where the session stands: check the real state of files and results instead of trusting earlier messages, and make concrete progress. " +
	"When the whole goal is achieved and you have verified it, call `goal` with status complete. " +
	"If you cannot go on without the user, call it with status blocked and say what you need. " +
	"That includes requirements or tests that contradict each other: say which ones, and do not get past them with code that only satisfies the check. " +
	"Otherwise end your turn, also to wait for background work; the next round starts by itself.]"

// GoalError explains why a goal command does not apply.
type GoalError string

func (e GoalError) Error() string { return string(e) }

const errNoGoal = GoalError("no goal is set for this session; set one with /goal and what to achieve")

// errGoalKept leaves a goal unchanged in Store.UpdateGoal.
var errGoalKept = errors.New("goal kept")

// Goal runs what follows /goal: pause, resume, or clear, and anything else is a new goal, which replaces the old one.
func (m *Manager) Goal(ctx context.Context, sessionID uuid.UUID, command string, attachments ...store.Attachment) (*store.Goal, error) {
	command = strings.TrimSpace(command)
	switch strings.ToLower(command) {
	case "":
		return nil, GoalError("say what to achieve, or use pause, resume, or clear")
	case "pause":
		return m.endGoal(ctx, sessionID, func(g *store.Goal) (*store.Goal, error) {
			if g.Status != store.GoalActive {
				return nil, GoalError("the goal is not active")
			}
			g.Status, g.Note = store.GoalPaused, ""
			return g, nil
		})
	case "clear":
		return m.endGoal(ctx, sessionID, func(*store.Goal) (*store.Goal, error) { return nil, nil })
	case "resume":
		return m.startGoal(ctx, sessionID, func(g *store.Goal) (*store.Goal, error) {
			if g == nil || g.Status == store.GoalDone {
				return nil, errNoGoal
			}
			g.Status, g.Note = store.GoalActive, ""
			if g.Rounds >= g.MaxRounds {
				g.MaxRounds = g.Rounds + goalRounds
			}
			return g, nil
		})
	}
	return m.startGoal(ctx, sessionID, func(*store.Goal) (*store.Goal, error) {
		return &store.Goal{ID: uuid.NewString()[:8], Objective: command, Status: store.GoalActive, MaxRounds: goalRounds, Attachments: attachments}, nil
	})
}

func (m *Manager) startGoal(ctx context.Context, sessionID uuid.UUID, change func(*store.Goal) (*store.Goal, error)) (*store.Goal, error) {
	sess, err := m.store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if sess.ParentID != nil {
		return nil, GoalError("a subagent works on its task only; set the goal in the main session")
	}
	if err := m.offerGoalTool(ctx, sess); err != nil {
		return nil, err
	}
	goal, err := m.store.UpdateGoal(ctx, sessionID, change)
	if err != nil {
		return nil, err
	}
	if err := m.store.ShowSession(ctx, sessionID); err != nil {
		return nil, err
	}
	m.dispatch(sessionID, func(a *SessionActor) bool { return a.armGoal() })
	return goal, nil
}

// endGoal changes the goal first and then ends its round, so no other round can start in between.
func (m *Manager) endGoal(ctx context.Context, sessionID uuid.UUID, change func(*store.Goal) (*store.Goal, error)) (*store.Goal, error) {
	goal, err := m.store.UpdateGoal(ctx, sessionID, func(g *store.Goal) (*store.Goal, error) {
		if g == nil || g.Status == store.GoalDone {
			return nil, errNoGoal
		}
		return change(g)
	})
	if err == nil {
		if a := m.lookup(sessionID); a != nil {
			a.cancelRound()
		}
	}
	return goal, err
}

// offerGoalTool adds the tool that ends a goal to a session whose frozen header is older than it.
func (m *Manager) offerGoalTool(ctx context.Context, sess *store.Session) error {
	isGoal := func(t config.ToolSpec) bool { return t.Name == goalTool }
	if slices.ContainsFunc(sess.RequestHeader.Tools, isGoal) {
		return nil
	}
	latest, err := m.cfg.Snapshot()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(latest.Tools, isGoal)
	if i < 0 {
		return GoalError("goals need the goal tool; add tools/goal.json from the Chaski release to your data folder")
	}
	header, err := sess.RequestHeader.WithTools(latest.Tools[i : i+1])
	if err != nil {
		return err
	}
	return m.store.UpdateSessionHeader(ctx, sess.ID, header)
}

type goalArgs struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

// runGoalTool lets the agent end the goal its turn started with.
func (m *Manager) runGoalTool(ctx context.Context, ec tools.ExecContext, args goalArgs) (tools.Output, error) {
	status, closing := store.GoalDone, "Goal completed. Now write the closing message to the user: the outcome, how you verified it, and anything left for them to review."
	switch args.Status {
	case "complete":
		args.Note = ""
	case "blocked":
		if strings.TrimSpace(args.Note) == "" {
			return tools.Output{}, errors.New("a blocked goal needs a note that says what you need from the user")
		}
		status, closing = store.GoalBlocked, "Goal blocked. Now write the closing message to the user: what is done, what stops you and what you tried, and exactly what you need from them."
	default:
		return tools.Output{}, fmt.Errorf("unknown status %q; use complete or blocked", args.Status)
	}
	id := m.Actor(ec.SessionID).turnGoal
	_, err := m.store.UpdateGoal(ctx, ec.SessionID, func(g *store.Goal) (*store.Goal, error) {
		switch {
		case g == nil || g.Status != store.GoalActive:
			return nil, errors.New("no goal is active in this session")
		case g.ID != id:
			return nil, errors.New("the user changed the goal during this turn; end your turn, and the next round brings the new one")
		}
		g.Status, g.Note = status, args.Note
		return g, nil
	})
	return tools.Output{Text: closing}, err
}

// armGoal lets rounds start whenever no message is waiting. It returns false if the actor has ended.
func (a *SessionActor) armGoal() bool {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return false
	}
	a.goalArmed, a.goalAfter, a.held = true, time.Time{}, false
	a.goalLastAnswer, a.goalSameCount = "", 0
	a.goalGen++
	a.mu.Unlock()
	a.signal()
	return true
}

// disarmGoal stops rounds unless the user armed the goal again after gen was read.
func (a *SessionActor) disarmGoal(gen int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.goalGen == gen {
		a.goalArmed = false
	}
}

func (a *SessionActor) goalState() (armed bool, gen int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.goalArmed, a.goalGen
}

// pauseGoal keeps rounds from starting after the user stopped the session.
func (a *SessionActor) pauseGoal() {
	armed, gen := a.goalState()
	if !armed {
		return
	}
	a.disarmGoal(gen)
	_, err := a.mgr.store.UpdateGoal(context.Background(), a.sessionID, func(g *store.Goal) (*store.Goal, error) {
		if g == nil || g.Status != store.GoalActive {
			return nil, errGoalKept
		}
		g.Status = store.GoalPaused
		return g, nil
	})
	a.logGoal(err)
}

// cancelRound disarms the goal and ends the running turn if it is a round of the goal. Queued messages go on.
func (a *SessionActor) cancelRound() {
	a.mu.Lock()
	a.goalArmed = false
	a.goalAfter = time.Time{}
	a.goalGen++
	cancel, done := a.cancelTurn, a.turnDone
	inRound := a.inRound
	a.mu.Unlock()
	if inRound {
		cancel()
		<-done
	}
}

// startRound counts a round and writes its message. It reports false when the goal is no longer active.
func (a *SessionActor) startRound(msg *QueuedMessage) bool {
	_, gen := a.goalState()
	goal, err := a.mgr.store.UpdateGoal(context.Background(), a.sessionID, func(g *store.Goal) (*store.Goal, error) {
		if g == nil || g.Status != store.GoalActive {
			return nil, errGoalKept
		}
		g.Rounds++
		return g, nil
	})
	if err != nil {
		a.logGoal(err)
		a.disarmGoal(gen)
		return false
	}
	msg.Text = fmt.Sprintf("[Goal round %d of %d]\n%s", goal.Rounds, goal.MaxRounds, goal.Objective)
	msg.note = goalPrompt
	if goal.Rounds == 1 {
		msg.Attachments = goal.Attachments
	}
	return true
}

// settleGoal decides after a turn whether the goal goes on, and reports whether it does.
func (a *SessionActor) settleGoal(r TurnResult) bool {
	armed, gen := a.goalState()
	if !armed {
		return false
	}
	active, limit, stuck := false, false, false
	ans := strings.TrimSpace(r.Answer)
	if r.Status == TurnOK && ans != "" {
		a.mu.Lock()
		if ans == a.goalLastAnswer {
			a.goalSameCount++
		} else {
			a.goalLastAnswer = ans
			a.goalSameCount = 1
		}
		stuck = a.goalSameCount >= goalStuckLimit
		a.mu.Unlock()
	}
	_, err := a.mgr.store.UpdateGoal(context.Background(), a.sessionID, func(g *store.Goal) (*store.Goal, error) {
		switch {
		case g == nil || g.Status != store.GoalActive:
			return nil, errGoalKept
		case r.Status == TurnFailed || r.Looped:
			g.Note = r.Problem
		case stuck:
			g.Note = fmt.Sprintf("No progress detected: the same answer was repeated %d rounds in a row without calling the goal tool.", goalStuckLimit)
		case g.Rounds >= g.MaxRounds:
			limit = true
			g.Note = fmt.Sprintf("Not reached after %d rounds.", g.Rounds)
		default:
			active = true
			return nil, errGoalKept
		}
		g.Status = store.GoalPaused
		return g, nil
	})
	a.logGoal(err)
	if !active {
		a.disarmGoal(gen)
		if limit && err == nil {
			a.appendNotice("The goal is paused: its rounds are used up. Resume it to go on.")
		} else if stuck && err == nil {
			a.appendNotice("The goal is paused: no progress was detected across repeated rounds. Resume it to go on.")
		}
		return false
	}
	if a.hasBackgroundWork() {
		a.mu.Lock()
		if a.goalGen == gen {
			a.goalAfter = time.Now().Add(goalWait)
			time.AfterFunc(goalWait, a.signal)
		}
		a.mu.Unlock()
	} else {
		a.mu.Lock()
		if a.goalGen == gen {
			a.goalAfter = time.Time{}
		}
		a.mu.Unlock()
	}
	return true
}

func (a *SessionActor) hasBackgroundWork() bool {
	for _, j := range a.mgr.Jobs(a.sessionID) {
		if j.Status == "running" {
			return true
		}
	}
	if a.mgr.helpers.inBackground(a.sessionID) {
		return true
	}
	children, _ := a.mgr.store.ChildSessions(context.Background(), a.sessionID)
	return slices.ContainsFunc(children, func(c store.Session) bool { return c.Status != "idle" })
}

func (a *SessionActor) logGoal(err error) {
	if err != nil && !errors.Is(err, errGoalKept) {
		log.Printf("session %s: goal: %v", a.sessionID, err)
	}
}

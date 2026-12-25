//go:build soak

package scale

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"chaski/internal/compaction"
	. "chaski/internal/soak/lab"
	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func exec(t *testing.T, c *pgx.Conn, sql string, args ...any) {
	if _, err := c.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// topics are words people search for, with the share of events that mention each.
const topics = `CASE WHEN random() < 0.10 THEN ' server' ELSE '' END || CASE WHEN random() < 0.02 THEN ' nginx' ELSE '' END ||
	CASE WHEN random() < 0.05 THEN ' timeout' ELSE '' END || CASE WHEN random() < 0.03 THEN ' backup' ELSE '' END ||
	CASE WHEN random() < 0.06 THEN ' script' ELSE '' END || CASE WHEN random() < 0.02 THEN ' report' ELSE '' END || CASE WHEN random() < 0.10 THEN ' error' ELSE '' END`

// fill writes sessions with ordinary traffic, spread over the given days. Words follow a skewed distribution over a
// vocabulary of 20000, as text does; the mix of kinds and sizes is that of real use.
func fill(t *testing.T, c *pgx.Conn, sessions, events, days int) {
	exec(t, c, `INSERT INTO sessions (title, workspace_path, request_header, last_seq, created_at, updated_at)
		SELECT 'work ' || i, '/w', '{}', $2, now() - make_interval(secs => $3::float8 * 86400 * i / $1), now() - make_interval(secs => $3::float8 * 86400 * i / $1)
		FROM generate_series(1, $1::int) i`, sessions, events, days)
	exec(t, c, `INSERT INTO session_events (session_id, seq, kind, payload, search_text, created_at)
		SELECT s.id, n, k.kind, jsonb_build_object('content', x.txt, 'name', 'execute', 'tool_call_id', 'c' || (n / 4)), x.txt, s.created_at + n * interval '3 seconds'
		FROM sessions s, generate_series(1, $1::int) n,
		LATERAL (SELECT (ARRAY['user/message','assistant/message','tool/call','tool/result'])[1 + n % 4] AS kind) k,
		LATERAL (SELECT string_agg('w' || floor(20000 * power(random(), 4))::int, ' ') || `+topics+` AS txt
			FROM generate_series(1, CASE n % 4 WHEN 3 THEN 160 WHEN 1 THEN 60 ELSE 25 END) g WHERE n > 0 AND s.id IS NOT NULL) x
		WHERE s.title LIKE 'work %'`, events)
	exec(t, c, `ANALYZE`)
}

func timed(n int, f func()) (median, worst time.Duration) {
	var all []time.Duration
	for range n {
		start := time.Now()
		f()
		all = append(all, time.Since(start))
	}
	slices.Sort(all)
	return all[n/2].Round(100 * time.Microsecond), all[n-1].Round(100 * time.Microsecond)
}

// Search and the session list with one, three, and six months of history.
func TestHistoryGrowth(t *testing.T) {
	st, c := Seeded(t)
	ctx := context.Background()
	total := 0
	for _, step := range []struct{ months, sessions int }{{1, 150}, {3, 300}, {6, 450}} {
		exec(t, c, `UPDATE sessions SET title = 'old' WHERE title LIKE 'work %'`)
		fill(t, c, step.sessions, 160, step.months*30)
		total += step.sessions * 160
		line := fmt.Sprintf("%d months, %d events:", step.months, total)
		for _, q := range []string{"nginx timeout", "server", "why does the backup script report an error", "zebra launch code", "what was it"} {
			hits := 0
			med, worst := timed(5, func() { h, _ := st.SearchSessions(ctx, q, store.SearchOptions{}); hits = len(h) })
			line += fmt.Sprintf(" %q %s (worst %s, %d hits);", q, med, worst, hits)
		}
		med, _ := timed(5, func() { _, _ = st.ListSessions(ctx, 100) })
		var size string
		_ = c.QueryRow(ctx, `SELECT pg_size_pretty(pg_database_size(current_database()))`).Scan(&size)
		Report(t, "%s list %s; database %s", line, med, size)
	}
}

// A fact that changed many times. What does the first search result say, and is the newest value in the results at all?
func TestSearchFindsNewestValue(t *testing.T) {
	st, c := Seeded(t)
	ctx := context.Background()
	fill(t, c, 150, 80, 180)
	rng := rand.New(rand.NewPCG(1, 2))
	for _, flips := range []int{2, 5, 10, 20, 40} {
		name := fmt.Sprint("heron", flips)
		first, inTen, pos := 0, 0, 0
		const trials = 20
		for trial := range trials {
			svc := fmt.Sprintf("%s%c", name, 'a'+trial)
			var newest uuid.UUID
			for i := range flips {
				sess, _ := st.CreateSession(ctx, store.NewSession{Title: svc, WorkspacePath: "/w"})
				// People repeat themselves more or less, which is all that full-text rank sees.
				text := fmt.Sprintf("Please run %s on port %d.", svc, 5000+i) + strings.Repeat(fmt.Sprintf(" The %s port matters.", svc), rng.IntN(4))
				_, _ = st.AppendEvent(ctx, sess.ID, store.EventInput{Kind: store.KindUserMessage, Payload: map[string]string{"content": text}, SearchText: text})
				newest = sess.ID
				exec(t, c, `UPDATE session_events SET created_at = now() - make_interval(days => $2) WHERE session_id = $1`, sess.ID, (flips-i)*180/flips)
			}
			hits, err := st.SearchSessions(ctx, svc+" port", store.SearchOptions{})
			if err != nil {
				t.Fatal(err)
			}
			for n, h := range hits {
				if h.SessionID == newest {
					inTen++
					pos += n + 1
					if n == 0 {
						first++
					}
					break
				}
			}
		}
		Report(t, "value changed %d times: newest value is the first hit in %d of %d, among the ten hits in %d of %d (mean position %.1f)", flips, first, trials, inTen, trials, float64(pos)/float64(max(inTen, 1)))
	}
}

// One session that lives for months, such as a Discord thread. What does each step cost before the model is even asked?
func TestMarathonSession(t *testing.T) {
	st, c := Seeded(t)
	ctx := context.Background()
	for _, events := range []int{1000, 5000, 20000, 60000} {
		exec(t, c, `UPDATE sessions SET title = 'old'`)
		fill(t, c, 1, events, 30)
		var id uuid.UUID
		_ = c.QueryRow(ctx, `SELECT id FROM sessions WHERE title LIKE 'work %'`).Scan(&id)
		// All but the last 200 events are folded into a summary, as compaction leaves them.
		_, _ = st.AppendEvent(ctx, id, store.EventInput{Kind: store.KindCompactionSum, Payload: map[string]any{"content": "sum",
			"surfaceOp": store.SurfaceOp{Op: "replace", StartSeq: 1, EndSeq: int64(events - 200)}}})
		start := time.Now()
		evs, _ := st.ListEvents(ctx, id)
		first := time.Since(start)
		var surface *store.Surface
		med, worst := timed(9, func() {
			live, _ := st.LiveEvents(ctx, id)
			surface = store.BuildSurface(live)
			compaction.Measure(live, surface, 0)
			surface, _ = st.DeriveSurface(ctx, id)
		})
		bytes := 0
		for _, ev := range evs {
			bytes += len(ev.Payload)
		}
		Report(t, "%d events (%d MB) of which %d messages are live: first load %s; every step after that %s (worst %s)", events, bytes>>20, len(surface.Messages), first.Round(time.Millisecond), med, worst)
	}
}

// Several long sessions at once, together larger than the 32 MB log cache.
func TestLogCacheThrash(t *testing.T) {
	st, c := Seeded(t)
	ctx := context.Background()
	for _, sessions := range []int{2, 4, 8, 16} {
		exec(t, c, `DELETE FROM sessions`)
		fill(t, c, sessions, 9000, 30)
		rows, _ := c.Query(ctx, `SELECT id FROM sessions`)
		ids, _ := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		for _, id := range ids {
			_, _ = st.ListEvents(ctx, id)
			_, _ = st.AppendEvent(ctx, id, store.EventInput{Kind: store.KindCompactionSum, Payload: map[string]any{"content": "sum",
				"surfaceOp": store.SurfaceOp{Op: "replace", StartSeq: 1, EndSeq: 8800}}})
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		const rounds = 4
		start := time.Now()
		for range rounds { // sessions take turns, as concurrent agents do
			for _, id := range ids {
				_, _ = st.DeriveSurface(ctx, id)
			}
		}
		took := time.Since(start) / time.Duration(rounds*sessions)
		runtime.ReadMemStats(&after)
		Report(t, "%d active sessions of 9000 events: %s per read, %d MB allocated per read", sessions, took.Round(100*time.Microsecond), (after.TotalAlloc-before.TotalAlloc)/uint64(rounds*sessions)>>20)
	}
}

// Sessions nobody has used for months still have an actor in memory.
func TestIdleActors(t *testing.T) {
	l := New(t, 0)
	s0 := runtime.NumGoroutine()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	const n = 400
	for i := range n {
		l.Run(l.Session(fmt.Sprint("s", i), "", nil), "hi")
	}
	time.Sleep(time.Second)
	runtime.GC()
	runtime.ReadMemStats(&after)
	Report(t, "after %d finished one-message sessions: %d goroutines still there, heap grew %d KB per session (test gateway included)", n, runtime.NumGoroutine()-s0, (int64(after.HeapAlloc)-int64(before.HeapAlloc))/n/1024)
	_ = json.Valid
}

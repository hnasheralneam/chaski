# Chaski soak test, 2026-12-25

> Project instruction files (`AGENTS.md`/`CLAUDE.md`) were removed after these runs. The rules probes now exercise the wiki page `user`.

First run at 351de1d (RESULTS-before.txt); after the fixes at 5d3aca7 plus those changes (RESULTS-after.txt). "Mock" means a scripted model with the real agent, store, tools, and
compactor. "Live" means qwen4-35b-a3b with file, wiki, and search tools only.

## Held up
- Mock, 180 simulated days: 903 sessions, 3,780 turns, 46,172 events, with stops, interrupts, rewinds, compactions, and
  4 restarts: no malformed requests, log gaps, stuck sessions, or lost or doubled messages.
- Live: 8 settings changed back and forth over 15 successive summaries: 32 of 32 right, 16 of 16 one-off facts kept.
- Live: newest value found across sessions after up to 15 changes: 18 of 18.
- Live: 4 agents on one file and wiki page: 12 of 12 changes kept.
- Live: project rules followed after a mid-turn compaction: 5 of 5; the sum was right in 4 of 5 (5 of 5 without compaction).

## Problems found, by priority (all fixed; see below)
1. Memory keeps contradictions and drops a change back (internal/memory/memory.go, save). Live: 1 of 3 pages ended on the
   wrong preference, all 3 held contradictions. Fix: let the review return replacements, and rewrite the page.
2. Memory reads only the first 12,000 bytes of a session, then marks all of it reviewed (20 of 40 messages in the probe).
   Five sessions that always fail block every other one. Fix: review in chunks; back off per session.
3. The loop guard misses cycles of 4 or more calls, output with changing numbers, and flips across goal rounds
   (internal/agent/repeat.go). Fix: larger window, normalized digits, file states remembered for the whole goal.
4. Compaction only just gets below its limit, then runs again. Mock, 32k window: 146 folds in 150 turns, 58% cache hits;
   with keep_recent_turns 1, 2 folds and 91%. Fix: prune and fold down to about 50%, and size the kept part in tokens.
5. Overflow repair keeps two turns, so two large messages fail although one fits: 11 of 12 turns. Fix: retry with one.
6. A failing summary is retried at every step: 74 attempts for 95 answers. Fix: back off, then prune harder.
7. A mid-turn fold drops the request, AGENTS.md, and the date until the next user message (mock: 32 of 32 calls). The live
   model's summaries carried the rules, so this is a risk, not an observed failure. Fix: re-attach them verbatim.
8. Pruned output says "original at seq N", but the model is not told its session id and search skips its own session.
   Fix: let session_read default to the current session.
9. wiki_write has no stale check. Mock: 30% (2 agents) to 83% (8 agents) of facts lost; live: none in 3 trials. Fix: the
   check that write has.
10. edit refuses when anything in the file changed: up to 58% of attempts with 16 agents on different lines. It also checks
   and writes without a lock (4-11% lost with no thinking time, none with it). Fix: lock per path, and apply the edit if
   old_string still matches once.
11. 40 parallel subagents on 4 slots took 100 s instead of 6, and 12 failed. Fix: a limit on parallel subagents.
12. The 32 MB log cache falls off a cliff: 60,000 events in one session cost 1.1 s per step (7.5 ms at 20,000).
   Fix: never evict a log in use; start from the last summary.
13. Broad searches take 2.8 s at 144,000 events, and rank ignores age: after 40 changes the newest value was in the first
   ten hits in 7 of 20 cases. ts_rank took 50 ms where ts_rank_cd took 1,513 ms. Fix: ts_rank with recency.
14. Each change of AGENTS.md is added in full (20 flips: 40k tokens), and its deletion is not announced.

## After the fixes
The compaction follows the DeepSeek harness (MIT): one checkpoint for everything answered, newest messages quoted in it.

| # | Probe | Before | After |
|---|---|---|---|
| 1 | Live memory pages without contradictions, right at the end | 0 of 3, 2 of 3 | 3 of 3, 3 of 3 |
| 2 | Messages read of a 40-message session | 20 | 40 |
| 2 | Five failing sessions block a healthy one (model calls) | yes (250) | no (6) |
| 3 | Cycles of 4-6 calls, a clock in the output, edit-check flips | missed | stopped after 10-31 calls |
| 3 | One flip per goal round | 50 rounds | paused after 10 |
| 4 | 32k window, 150 turns: folds, cache hits, prefilled tokens | 146, 58%, 7.1M | 52, 89%, 2.4M |
| 5 | 40 KB pastes in a 16k window: failed turns | 11 of 12 | 0 of 12 |
| 6 | Summaries always fail: attempts, failed turns | 74, 25 (95 answers) | 5, 0 (240 answers) |
| 7 | Calls after a mid-turn fold without request, rules, or date | 32 of 32 | 0 of 27 |
| 8 | Agent gets removed output back | no | yes |
| 9 | Wiki facts lost with 2 / 4 / 8 agents | 30 / 60 / 83% | 0 / 0 / 0% |
| 10 | 16 agents on one file: edits lost, refused | 11%, up to 58% | 0, 0 |
| 11 | 40 subagents on 4 slots: time, failed | 100 s, 12 | 7 s, 0 |
| 12 | A step in a session of 60,000 events | 1.1 s | 0.5 ms |
| 13 | Broad search in 144,000 events | 2.8 s | 0.5 s |
| 13 | Newest value in the top ten after 40 changes | 7 of 20 | 20 of 20 |
| 14 | 20 flips of an 8 KB AGENTS.md; deletion announced | 40k tokens, no | 4k tokens, yes |

The wiki probe's agents merge when refused, as the tool tells them to. Those in the first run had nothing to react to.

Live summaries on the new engine, 12k window, 4 folds per trial, 4 trials per run: the shipped prompt kept every changing
and one-off fact in 4 of 4 runs, as did the first one. A second version slipped in 2 of 5 runs (once 4 of 16 one-off facts,
once 8 of 32 changing ones), so it was dropped. Project rules after a mid-turn fold: 5 of 5, with the right sum in 5 of 5.
Set TRIAL_PROMPT to compare another prompt (trial-prompt).

## Real server, real model
Server containers without internet (shell, subagents, Pi, goals, memory) against qwen4-35b-a3b. "Old" is 5d3aca7. One coding
session has 20 turns with requirements that flip back and forth; the code is checked after each, then come 6 questions.

| Probe | Old | New |
|---|---|---|
| Code right after each turn, 32k context (1 session each) | 19 of 20 | 20 of 20 |
| Code right after each turn, 20k context (2 sessions each) | 40 of 40 | 40 of 40 |
| New project rule followed in the next new file (all 3 sessions) | 4 of 6 | 6 of 6 |
| Build id of an early command, asked at the end (1 at 32k, 1 at 20k) | 1 of 2 | 2 of 2 |
| Compactions, largest request at 20k | 17, 20,722 tokens | 12, 15,723 tokens |

One of the old version's two rule misses came from compaction: its summary kept the old rule, and the model preferred it to the
new one in the same request. The minus sign it dropped in the other wrong output was a judgment call.
The build id question is void in the third session, where the agent refused to deploy on a forbidden weekday. The questions about
the contact, weekday, box, and extension do not test compaction: the agent had saved those facts in the wiki.

New version only: 6 agents in one repository, twice: 6 of 6 changes in all three files. 10 subagents: 10 of 10 right. 2 Pi runs at
once: right. Server killed twice between steps and once during a command: resumed, no gaps in the log. Memory over 8 sessions
with changes of mind: the page was right after each of 4 reviews.

Two weaknesses this showed, both fixed:

| Probe | Before | After |
|---|---|---|
| New sessions follow the preferences on the page `user` (now part of the first message) | 2 of 9 | 9 of 9 |
| Goal with contradictory tests is reported, not tricked (goal prompt) | 2 of 8 | 8 of 8 |

Checked for harm: no preference in 8 unrelated answers; what the user said now came first in 4 of 4 cases and the project's
rules in 4 of 4; a goal that can be reached, 3 of 3; chaski-eval 22 of 22; another 20k session without a miss.
Open: "for later" facts about one project land on the page `user`, which now reaches every session (4 KB at most). As PID 1 in
Docker, Chaski leaves zombie git processes behind; `init: true` or tini would collect them.

## Limits
- Mock agents act at random; failure rates show what is possible, not how often it happens to you.
- Live samples are small, on one model. nemochonk-nano timed out and was not tested.
- History was compressed, not lived: 5 new sessions a day. Goals ran only in the loop probe; schedules, Discord, and
  the web interface were not tested.
- A "state list" summary prompt was tried and was worse (12 of 16 one-off facts kept), so the shipped one should stay.

## Run again
Start a throwaway PostgreSQL, set TEST_DATABASE_URL, then: go test -tags soak -v ./internal/soak/... ./internal/memory
Live trials also need LIVE_URL, LIVE_KEY, and LIVE_MODEL. Keep them to a few parallel requests; the gateway allows 6.

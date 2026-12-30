package api

import (
	"context"
	"encoding/json"
	"testing"

	"chaski/internal/compaction"
	"chaski/internal/config"
	"chaski/internal/store"

	"github.com/google/uuid"
)

// rawDetail is a session detail as the client receives it, with the optional keys kept raw.
type rawDetail struct {
	Session        map[string]json.RawMessage
	Events         []store.Event
	TokenStats     compaction.TokenStats `json:"token_stats"`
	HasMore        bool                  `json:"has_more"`
	HeaderOutdated *bool                 `json:"header_outdated"`
	Children       []store.Session
	Raw            map[string]json.RawMessage `json:"-"`
}

func (s *site) detail(path string) rawDetail {
	s.t.Helper()
	raw := s.do("GET", path, "", 200)
	var d rawDetail
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		s.t.Fatalf("%v: %s", err, raw)
	}
	if err := json.Unmarshal([]byte(raw), &d.Raw); err != nil {
		s.t.Fatal(err)
	}
	return d
}

func (s *site) add(id uuid.UUID, kind, content string) store.Event {
	s.t.Helper()
	in := store.EventInput{Kind: kind, Source: "web", Payload: map[string]any{"content": content}}
	if kind == store.KindToolResult {
		in.Payload = map[string]any{"tool_call_id": "c1", "name": "read", "content": content}
	}
	if kind == store.KindAssistantMessage {
		in.Telemetry = map[string]any{"prompt_tokens": 100, "completion_tokens": 10}
	}
	ev, err := s.st.AppendEvent(context.Background(), id, in)
	if err != nil {
		s.t.Fatal(err)
	}
	return *ev
}

func TestDeltaReturnsOnlyNewerEventsAndOnlyWhatChanged(t *testing.T) {
	s := newSite(t, "")
	sess, err := s.st.CreateSession(context.Background(), store.NewSession{
		WorkspacePath: t.TempDir(), Title: "T",
		Header: &config.RequestHeader{SystemPrompt: "sys", ToolsJSON: json.RawMessage("[]"), HeaderHash: "h1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	path, id := "/api/sessions/"+sess.ID.String(), sess.ID
	s.add(id, store.KindUserMessage, "question")
	s.add(id, store.KindToolResult, "hello")
	initial := s.detail(path)
	if len(initial.Events) != 2 || initial.HeaderOutdated == nil {
		t.Fatalf("initial detail: %d events, outdated=%v", len(initial.Events), initial.HeaderOutdated)
	}
	var hdr struct {
		HeaderHash string `json:"header_hash"`
	}
	if err := json.Unmarshal(initial.Session["request_header"], &hdr); err != nil || hdr.HeaderHash != "h1" {
		t.Fatalf("initial request header = %s (%v)", initial.Session["request_header"], err)
	}
	hash := hdr.HeaderHash

	// A tool result changes the surface, but the measurement is not redone until a step's answer arrives.
	s.add(id, store.KindToolResult, "more output that would change a fresh measurement")
	delta := s.detail(path + "?after=2&header=" + hash)
	if len(delta.Events) != 1 || delta.Events[0].Seq != 3 {
		t.Fatalf("delta events = %+v", delta.Events)
	}
	if delta.TokenStats != initial.TokenStats {
		t.Errorf("token stats were remeasured for a tool result: %+v, was %+v", delta.TokenStats, initial.TokenStats)
	}
	if delta.HasMore {
		t.Error("a delta has no older page")
	}
	if _, ok := delta.Raw["header_outdated"]; ok {
		t.Error("header_outdated was computed without check=1")
	}
	if _, ok := delta.Raw["children"]; ok {
		t.Error("children were read without children=1")
	}
	if _, ok := delta.Session["request_header"]; ok {
		t.Error("a header the client holds went along")
	}
	if len(delta.Session["seen_at"]) == 0 || string(delta.Session["seen_at"]) == "null" {
		t.Error("new events did not mark the session seen")
	}

	// Without the header the client holds, the session arrives with its request header and updated outdated flag.
	withHeader := s.detail(path + "?after=2")
	if _, ok := withHeader.Session["request_header"]; !ok {
		t.Error("the request header the client lacks was omitted")
	}
	if withHeader.HeaderOutdated == nil || !*withHeader.HeaderOutdated {
		t.Errorf("header_outdated = %v, want true when header differs", withHeader.HeaderOutdated)
	}
	// Reloading the session's header causes a delta sent with the old header hash to return header_outdated=false.
	s.do("POST", path+"/reload-tools", "", 200)
	afterReload := s.detail(path + "?after=2&header=" + hash)
	if afterReload.HeaderOutdated == nil || *afterReload.HeaderOutdated {
		t.Errorf("header_outdated after reload = %v, want false", afterReload.HeaderOutdated)
	}
	// check=1 and children=1 ask for the optional parts.
	s.add(id, store.KindAssistantMessage, "answer")
	checked := s.detail(path + "?after=3&check=1&children=1&header=" + hash)
	if checked.HeaderOutdated == nil || checked.Children == nil {
		t.Fatalf("optional parts missing: outdated=%v children=%v", checked.HeaderOutdated, checked.Children)
	}
	// An answer changes the measurement, and it matches a fresh one over the whole log.
	full := s.detail(path)
	if checked.TokenStats != full.TokenStats {
		t.Errorf("stats after an answer = %+v, a fresh measurement gives %+v", checked.TokenStats, full.TokenStats)
	}
}

func TestDeltaOfAnUnknownSessionIsNotFound(t *testing.T) {
	s := newSite(t, "")
	s.do("GET", "/api/sessions/"+uuid.NewString()+"?after=3", "", 404)
}

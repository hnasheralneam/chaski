package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"chaski/internal/llm"
)

const listed = `{
 "zeta": {"name":"Zeta","npm":"@ai-sdk/openai-compatible","api":"https://zeta.example/v1/","env":["ZETA_API_KEY"],"doc":"https://zeta.example/docs","models":{
   "eyes":{"tool_call":true,"modalities":{"input":["text","image"]},"limit":{"context":64000}},
   "draw":{"tool_call":false,"modalities":{"input":["text"]},"limit":{"context":1000}}}},
 "alpha": {"name":"alpha","npm":"@ai-sdk/openai-compatible","api":"https://alpha.example/v1","doc":"javascript:alert(1)","models":{}},
 "openai": {"name":"OpenAI","npm":"@ai-sdk/openai","env":["OPENAI_API_KEY"],"models":{"gpt":{"tool_call":true,"limit":{"context":1000,"input":900}}}},
 "amazon-bedrock": {"name":"Bedrock","npm":"@ai-sdk/amazon-bedrock","models":{}},
 "claude-only": {"name":"C","npm":"@ai-sdk/anthropic","api":"https://c.example/v1","models":{}}
}`

func TestList(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, listed) }))
	defer srv.Close()
	l := &List{URL: srv.URL}
	all, err := l.All(context.Background())
	if err != nil || len(all) != 3 || all[0].ID != "openai" || all[1].ID != "alpha" || all[2].ID != "zeta" {
		t.Fatalf("%+v %v", all, err)
	}
	if all[0].BaseURL != "https://api.openai.com/v1" || all[2].BaseURL != "https://zeta.example/v1" || all[2].KeyName != "ZETA_API_KEY" || all[1].Doc != "" {
		t.Fatalf("%+v", all)
	}

	got := l.Models(context.Background(), "zeta", []llm.DiscoveredModel{{ID: "draw"}, {ID: "eyes"}, {ID: "new"}})
	if len(got) != 2 || got[0].ID != "eyes" || got[0].ListedContext != 64000 || !*got[0].SupportsVision || got[1].ID != "new" {
		t.Fatalf("%+v", got)
	}
	if got := l.Models(context.Background(), "openai", nil); len(got) != 1 || got[0].ListedContext != 900 {
		t.Fatalf("%+v", got)
	}
	if calls != 1 {
		t.Fatalf("downloaded %d times", calls)
	}
}

func TestListWithoutConnection(t *testing.T) {
	all, err := (&List{URL: "http://127.0.0.1:1"}).All(context.Background())
	if err == nil || len(all) != len(known) {
		t.Fatalf("%d providers, %v", len(all), err)
	}
}

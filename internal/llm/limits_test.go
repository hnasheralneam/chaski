package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestContextLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		pages map[string]string
		want  map[string]int
	}{
		"the smallest deployment wins": {map[string]string{
			"/model/info": `{"data":[{"model_name":"q","model_info":{"max_input_tokens":524288}},{"model_name":"q","model_info":{"max_input_tokens":262144,"max_tokens":524288}},{"model_name":"n","model_info":{"max_input_tokens":null,"max_tokens":1048576}},{"model_name":"u","model_info":{}}]}`,
			"/v1/models":  `{"data":[{"id":"q","max_input_tokens":524288},{"id":"undescribed","context_length":9000}]}`,
		}, map[string]int{"q": 262144, "n": 1048576, "undescribed": 9000}},
		"other gateways": {map[string]string{
			"/v1/models": `{"data":[{"id":"v","max_model_len":32768},{"id":"l","meta":{"n_ctx":8192}},{"id":"x"}]}`,
		}, map[string]int{"v": 32768, "l": 8192}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page, ok := tc.pages[r.URL.Path]
				if !ok {
					http.NotFound(w, r)
				}
				fmt.Fprint(w, page)
			}))
			defer srv.Close()
			got, err := NewClient(srv.URL, "").ContextLimits(context.Background())
			if err != nil || !maps.Equal(got, tc.want) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestRefusedEffortIsReplaced(t *testing.T) {
	for _, tc := range []struct{ name, refusal, want, sent string }{
		{"none", `reasoning_effort should be one of ['low', 'high', 'max'].\n\nLiteLLM: model group 'none' failed`, "none", "low"},
		{"medium", `reasoning_effort should be one of ['low', 'high', 'max'].`, "medium", "high"},
		{"no effort at all", `m does not support parameters: ['reasoning_effort']`, "high", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Effort string `json:"reasoning_effort"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if sent = append(sent, body.Effort); body.Effort != tc.sent {
					w.WriteHeader(400)
					fmt.Fprintf(w, `{"error":{"message":"%s"}}`, tc.refusal)
					return
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\n")
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "")
			for range 2 {
				resp, err := c.StreamChat(context.Background(), ChatRequest{Model: "m", Effort: tc.want}, nil)
				if err != nil || resp.Effort != tc.sent {
					t.Fatalf("resp=%+v err=%v", resp, err)
				}
			}
			// The second request goes straight to the level that works.
			if !slices.Equal(sent, []string{tc.want, tc.sent, tc.sent}) {
				t.Fatalf("sent %q", sent)
			}
		})
	}
}

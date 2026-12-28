package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/providers"
)

func TestEndpointsAPI(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/list":
			fmt.Fprint(w, `{"acme":{"name":"Acme","npm":"@ai-sdk/openai-compatible","api":"https://acme.example/v1","models":{"big":{"tool_call":true,"limit":{"context":70000}}}}}`)
		case r.URL.Path == "/none/v1/models":
			http.NotFound(w, r)
		case r.Header.Get("Authorization") != "Bearer secret-good":
			w.WriteHeader(401)
			fmt.Fprintf(w, `{"error":{"message":"bad key %s"}}`, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		case r.URL.Path == "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"big"},{"id":"own","context_length":8000}]}`)
		case r.URL.Path == "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			switch {
			case strings.Contains(string(body), `"plain"`):
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"plain does not support tools (secret-good)"}}`)
			case strings.Contains(string(body), `"mute"`):
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			default:
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello.\"},\"finish_reason\":\"stop\"}]}\n\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer service.Close()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("litellm: {base_url: 'http://gateway.local', default_alias: main, models: {main: {model: m}}}\ncoding_agent_model_alias: main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: cfg, providers: &providers.List{URL: service.URL + "/list"}}
	h := s.Handler()
	call := func(method, url, body string, status int, out any) {
		t.Helper()
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Host = "localhost"
		h.ServeHTTP(rec, r)
		if rec.Code != status {
			t.Fatalf("%s %s: %d, want %d: %s", method, url, rec.Code, status, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret-") {
			t.Fatalf("a key leaks: %s", rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	endpoint := func(path, key string) string {
		return fmt.Sprintf(`{"provider":"acme","name":"Acme","base_url":%q,"api_key":%q}`, service.URL+path, key)
	}

	call("POST", "/api/config/endpoints", endpoint("/v1", "secret-bad"), 400, nil)
	if len(cfg.Endpoints()) != 0 {
		t.Fatal("a refused key was saved")
	}
	var saved struct {
		ID     string
		Models []struct {
			ID            string `json:"id"`
			ContextWindow int    `json:"context_window"`
			ListedContext int    `json:"listed_context"`
		}
		Endpoints []endpointInfo
	}
	call("POST", "/api/config/endpoints", endpoint("/v1", "secret-good"), 200, &saved)
	if saved.ID != "acme" || len(saved.Models) != 2 || saved.Models[0].ListedContext != 70000 || saved.Models[1].ContextWindow != 8000 || len(saved.Endpoints) != 2 || !saved.Endpoints[1].KeySet {
		t.Fatalf("%+v", saved)
	}
	// A second key for the same service is an endpoint of its own; without a model list, the public one is offered.
	call("POST", "/api/config/endpoints", endpoint("/none/v1", "secret-good"), 200, &saved)
	if saved.ID != "acme-2" || len(saved.Models) != 1 {
		t.Fatalf("%+v", saved)
	}

	call("PUT", "/api/config/endpoints/acme", fmt.Sprintf(`{"name":"Renamed","base_url":%q}`, service.URL+"/v1"), 200, nil)
	if e, _ := cfg.Endpoint("acme"); e.Name != "Renamed" || e.APIKey != "secret-good" || e.Provider != "acme" {
		t.Fatalf("%+v", e)
	}
	call("GET", "/api/config/models/discover?endpoint=acme", "", 200, nil)
	call("GET", "/api/config/models/discover?endpoint=gone", "", 404, nil)
	call("GET", "/api/config/providers", "", 200, nil)
	var answer struct{ Reply, Error string }
	call("POST", "/api/config/models/test", `{"endpoint":"acme","model":"big"}`, 200, &answer)
	if answer.Reply != "Hello." {
		t.Fatalf("%+v", answer)
	}
	call("POST", "/api/config/models/test", `{"endpoint":"acme","model":"plain"}`, 502, &answer)
	if !strings.Contains(answer.Error, "does not support tools") {
		t.Fatalf("%+v", answer)
	}
	call("POST", "/api/config/models/test", `{"endpoint":"acme","model":"mute"}`, 502, nil)
	call("POST", "/api/config/models/test", `{"endpoint":"gone","model":"big"}`, 404, nil)
	call("POST", "/api/config/models/test", `{"endpoint":"acme","model":" "}`, 400, nil)
	var settings settingsResponse
	call("DELETE", "/api/config/endpoints/acme-2", "", 200, &settings)
	if len(settings.Endpoints) != 2 || settings.ContextLimits["acme"]["own"] != 8000 {
		t.Fatalf("%+v", settings)
	}
	call("DELETE", "/api/config/endpoints/acme-2", "", 400, nil)
}

func TestManagedInstanceRefusesEndpoints(t *testing.T) {
	asked := false
	service := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer service.Close()
	s := &Server{cfg: &config.Config{Server: config.ServerConfig{Managed: true}}, providers: &providers.List{URL: service.URL}}
	for _, route := range [][2]string{{"GET", "/api/config/providers"}, {"POST", "/api/config/endpoints"}, {"PUT", "/api/config/endpoints/x"}, {"DELETE", "/api/config/endpoints/x"}} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(route[0], route[1], strings.NewReader(fmt.Sprintf(`{"name":"x","base_url":%q}`, service.URL)))
		r.Host = "localhost"
		s.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Relay dashboard") {
			t.Errorf("%v: %d %s", route, rec.Code, rec.Body)
		}
	}
	if asked {
		t.Error("a managed instance contacted a service on its own")
	}
}

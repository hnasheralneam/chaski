package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/llm"
	"chaski/internal/providers"
	"chaski/internal/store"
)

// endpointInfo is an endpoint as clients see it. Keys are never sent back.
type endpointInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"base_url"`
	Provider string `json:"provider"`
	KeySet   bool   `json:"key_set"`
}

// endpointList returns the main gateway, if there is one, and then the added endpoints by name.
func (s *Server) endpointList() []endpointInfo {
	info := func(id string, e config.Endpoint) endpointInfo {
		return endpointInfo{ID: id, Name: e.Name, BaseURL: e.BaseURL, Provider: e.Provider, KeySet: e.APIKey != ""}
	}
	out := []endpointInfo{}
	if e, err := s.cfg.Endpoint(""); err == nil && e.BaseURL != "" {
		out = append(out, info("", e))
	}
	added := s.cfg.Endpoints()
	for _, id := range slices.SortedFunc(maps.Keys(added), func(a, b string) int {
		return strings.Compare(strings.ToLower(added[a].Name)+"\x00"+a, strings.ToLower(added[b].Name)+"\x00"+b)
	}) {
		out = append(out, info(id, added[id]))
	}
	return out
}

// unlessManaged keeps users of a managed instance from going around the relay's key policy and usage records.
func (s *Server) unlessManaged(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Server.Managed {
			writeErr(w, http.StatusForbidden, config.ErrManaged)
			return
		}
		h(w, r)
	}
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := s.providers.All(ctx)
	res := map[string]any{"providers": list, "source": providers.Source}
	if err != nil {
		res["problem"] = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
}

// discover asks an endpoint for its models. Some services have no list of their own, which is not an error.
func (s *Server) discover(ctx context.Context, e config.Endpoint) ([]llm.DiscoveredModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	models, err := llm.NewEndpointClient(e).DiscoverModels(ctx)
	var api *llm.APIError
	if errors.As(err, &api) && (api.Status == http.StatusNotFound || api.Status == http.StatusMethodNotAllowed) && e.Provider != "" {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	return s.providers.Models(ctx, e.Provider, models), nil
}

func (s *Server) handleDiscoverModels(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("endpoint")
	e, err := s.cfg.Endpoint(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	models, err := s.discover(r.Context(), e)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.cfg.SetContextLimits(id, llm.Limits(models))
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

// handleSaveEndpoint adds an endpoint, or changes the one in the path. It is saved only once it has answered, so that a
// mistyped key or address shows right away. An empty key keeps the stored one.
func (s *Server) handleSaveEndpoint(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var e config.Endpoint
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&e); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if id != "" {
		old, err := s.cfg.Endpoint(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		e.Provider = old.Provider
		if strings.TrimSpace(e.APIKey) == "" {
			e.APIKey = old.APIKey
		}
	}
	e, err := e.Clean()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	models, err := s.discover(r.Context(), e)
	if err != nil {
		writeErr(w, http.StatusBadRequest, endpointProblem(e, err))
		return
	}
	if id, err = s.cfg.SaveEndpoint(id, e); err != nil {
		writeSettingsErr(w, err)
		return
	}
	s.cfg.SetContextLimits(id, llm.Limits(models))
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "models": models, "endpoints": s.endpointList()})
}

// endpointProblem words a failed request to an endpoint for the user, without its key.
func endpointProblem(e config.Endpoint, err error) error {
	msg := fmt.Sprintf("%s cannot be reached: %v", e.Name, err)
	var api *llm.APIError
	if errors.As(err, &api) {
		msg = fmt.Sprintf("%s refused with status %d: %s", e.Name, api.Status, api.Message)
	}
	if e.APIKey != "" {
		msg = strings.ReplaceAll(msg, e.APIKey, "[key]")
	}
	return errors.New(msg)
}

// testTool goes along with a test, because some services refuse tools for models that cannot call them.
const testTool = `[{"type":"function","function":{"name":"noop","description":"Does nothing. Do not call it.","parameters":{"type":"object","properties":{}}}}]`

// handleTestModel asks a model for a short answer the way a chat would, so that a problem shows before it is saved.
func (s *Server) handleTestModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Model = strings.TrimSpace(body.Model); body.Model == "" {
		writeErr(w, http.StatusBadRequest, errors.New("name the model to test"))
		return
	}
	e, err := s.cfg.Endpoint(body.Endpoint)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute) // local models may have to load first
	defer cancel()
	resp, err := llm.NewEndpointClient(e).StreamChat(ctx, llm.ChatRequest{
		Model: body.Model, ToolsJSON: json.RawMessage(testTool), HasFallback: true,
		Messages: []store.WireMessage{{Role: "user", Content: "Say hello in one short sentence."}},
	}, nil)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		err = fmt.Errorf("%s did not finish an answer within 3 minutes", body.Model)
	case err != nil:
		err = endpointProblem(e, err)
	case resp.Content == "" && resp.Reasoning == "" && len(resp.ToolCalls) == 0:
		err = fmt.Errorf("%s sent an empty answer", body.Model)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"reply": store.Truncate(strings.TrimSpace(resp.Content), 300)})
}

func (s *Server) handleRemoveEndpoint(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.RemoveEndpoint(r.PathValue("id")); err != nil {
		writeSettingsErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

func writeSettingsErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, config.ErrInvalidSettings) {
		status = http.StatusBadRequest
	}
	writeErr(w, status, err)
}

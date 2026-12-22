package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/yexca/kikoto/backend/internal/asr"
	"github.com/yexca/kikoto/backend/internal/kikotohelper"
	"github.com/yexca/kikoto/backend/internal/outbound"
)

type asrProviderResponse struct {
	ID              string      `json:"id"`
	PresetID        string      `json:"presetId"`
	Name            string      `json:"name"`
	BaseURL         string      `json:"baseUrl"`
	Boundary        string      `json:"boundary"`
	MaxContentClass string      `json:"maxContentClass"`
	Scope           string      `json:"scope,omitempty"`
	Port            int         `json:"port,omitempty"`
	Enabled         bool        `json:"enabled"`
	HasAPIKey       bool        `json:"hasApiKey"`
	EnabledModels   []string    `json:"enabledModels"`
	DefaultModel    string      `json:"defaultModel"`
	Models          []asr.Model `json:"models"`
}

func (s *Server) asrResponse(p asr.Provider) asrProviderResponse {
	return asrProviderView(p, s.cfg.HostProxyAddress())
}

// asrProviderView presents a service whose same-machine host is host.
func asrProviderView(p asr.Provider, host string) asrProviderResponse {
	return asrProviderResponse{ID: p.ID, PresetID: p.PresetID, Name: p.Name, BaseURL: p.Endpoint(host), Boundary: p.Boundary, MaxContentClass: p.MaxContentClass, Scope: p.Scope, Port: p.Port, Enabled: p.Enabled, HasAPIKey: p.APIKey != "", EnabledModels: p.EnabledModels, DefaultModel: p.DefaultModel, Models: p.Models}
}

func writeASRDisabled(w http.ResponseWriter) {
	writeAPIError(w, 403, "asr_disabled", "Speech recognition is unavailable in Demo.", false)
}

func (s *Server) listASRProviders(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	if s.cfg.IsDemo() {
		writeDemoASRServices(w)
		return
	}
	providers, err := s.asrStore.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	result := []asrProviderResponse{}
	for _, p := range providers {
		result = append(result, s.asrResponse(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": result, "presets": asr.Presets, "hostAddress": s.cfg.HostProxyAddress()})
}

type asrProviderPayload struct {
	PresetID        string    `json:"presetId"`
	Name            string    `json:"name"`
	BaseURL         *string   `json:"baseUrl"`
	APIKey          *string   `json:"apiKey"`
	Boundary        string    `json:"boundary"`
	MaxContentClass *string   `json:"maxContentClass"`
	Scope           string    `json:"scope"`
	Port            *int      `json:"port"`
	Enabled         *bool     `json:"enabled"`
	EnabledModels   *[]string `json:"enabledModels"`
	DefaultModel    *string   `json:"defaultModel"`
}

func (s *Server) saveASRProvider(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsDemo() {
		writeASRDisabled(w)
		return
	}
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	if !s.requireServiceNotice(w, r) {
		return
	}
	var body asrProviderPayload
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeAPIError(w, 400, "invalid_asr_config", "Invalid speech recognition configuration.", false)
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		writeAPIError(w, 400, "invalid_asr_config", "Send exactly one service configuration.", false)
		return
	}
	id := r.PathValue("id")
	p := asr.Provider{PresetID: body.PresetID, Enabled: true}
	if id != "" {
		current, err := s.asrStore.Get(r.Context(), id)
		if errors.Is(err, asr.ErrNotFound) {
			writeAPIError(w, 404, "asr_not_found", "Speech recognition service not found.", false)
			return
		}
		if err != nil {
			writeError(w, err)
			return
		}
		p = current
	}
	if body.PresetID != "" {
		p.PresetID = body.PresetID
	}
	if body.Name != "" {
		p.Name = body.Name
	}
	if body.BaseURL != nil {
		p.BaseURL = *body.BaseURL
	}
	if body.Boundary != "" {
		p.Boundary = body.Boundary
	}
	if body.MaxContentClass != nil {
		if *body.MaxContentClass == "" {
			writeAPIError(w, 400, "invalid_asr_config", "Choose one explicit content receive maximum.", false)
			return
		}
		p.MaxContentClass = *body.MaxContentClass
	}
	if body.Scope != "" {
		p.Scope = body.Scope
	}
	if body.Port != nil {
		p.Port = *body.Port
	}
	if body.Enabled != nil {
		p.Enabled = *body.Enabled
	}
	if body.EnabledModels != nil {
		p.EnabledModels = *body.EnabledModels
	}
	if body.DefaultModel != nil {
		p.DefaultModel = *body.DefaultModel
	}
	saved, err := s.asrStore.Mutate(r.Context(), id, p, body.APIKey, false)
	if errors.Is(err, asr.ErrNotFound) {
		writeAPIError(w, 404, "asr_not_found", "Speech recognition service not found.", false)
		return
	}
	if err != nil {
		writeAPIError(w, 400, "invalid_asr_config", "Check the service, location, port, endpoint and model settings.", false)
		return
	}
	writeJSON(w, http.StatusOK, s.asrResponse(saved))
}

func (s *Server) deleteASRProvider(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsDemo() {
		writeASRDisabled(w)
		return
	}
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	if _, err := s.asrStore.Mutate(r.Context(), r.PathValue("id"), asr.Provider{}, nil, true); err != nil {
		writeAPIError(w, 404, "asr_not_found", "Speech recognition service not found.", false)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) fetchASRModels(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsDemo() {
		writeASRDisabled(w)
		return
	}
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	if !s.requireServiceNotice(w, r) {
		return
	}
	p, err := s.asrStore.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAPIError(w, 404, "asr_not_found", "Speech recognition service not found.", false)
		return
	}
	client, closeClient, err := s.asrClient(r.Context(), p, 20*time.Second)
	if err != nil {
		writeAPIFailure(w, err, 502, "asr_models_failed", "Models could not be fetched.", false)
		return
	}
	defer closeClient()
	models, err := client.Models(r.Context())
	if errors.Is(err, kikotohelper.ErrNotInstalled) {
		writeAPIFailure(w, err, 502, "service_model_not_installed", "The service has no installed model. Install one in the service first.", false)
		return
	}
	if err != nil {
		writeAPIFailure(w, err, 502, "asr_models_failed", "Models could not be fetched. Check the endpoint and key.", false)
		return
	}
	p, err = s.asrStore.Models(r.Context(), p, models)
	if err != nil {
		writeAPIError(w, 409, "asr_config_changed", "Service settings changed. Fetch models again.", false)
		return
	}
	writeJSON(w, 200, s.asrResponse(p))
}

// listASRServices offers the enabled services with a model to library writers
// choosing where to transcribe, without connection details.
func (s *Server) listASRServices(w http.ResponseWriter, r *http.Request) {
	if s.cfg.IsDemo() {
		writeASRDisabled(w)
		return
	}
	if _, ok := s.requirePermission(w, r, "library:write"); !ok {
		return
	}
	providers, err := s.asrStore.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	result := []map[string]any{}
	for _, p := range providers {
		if p.Enabled && p.DefaultModel != "" {
			capabilities := map[string]asrModelCapability{}
			for _, model := range p.EnabledModels {
				capabilities[model] = newASRModelCapability(p.ModelInfo(model))
			}
			result = append(result, map[string]any{"id": p.ID, "name": p.Name, "defaultModel": p.DefaultModel, "models": p.EnabledModels, "capabilities": capabilities, "boundary": p.Boundary, "maxContentClass": p.MaxContentClass})
		}
	}
	writeJSON(w, 200, result)
}

// asrModelCapability is what an enabled model writes: the language it hears,
// the direction it translates, or, unknown, any language.
type asrModelCapability struct {
	Kind         string           `json:"kind"`
	Multilingual bool             `json:"multilingual,omitempty"`
	Languages    []string         `json:"languages,omitempty"`
	Translation  *asr.Translation `json:"translation,omitempty"`
}

func newASRModelCapability(model asr.Model) asrModelCapability {
	capability := asrModelCapability{Kind: model.Capability()}
	switch capability.Kind {
	case asr.CapabilityTranscribe:
		capability.Multilingual, capability.Languages = model.Multilingual, model.Languages
	case asr.CapabilityTranslate:
		capability.Translation = model.Translation
	}
	return capability
}

// asrConfigHash identifies everything that decides where audio goes and how
// model transcribes it, including what the service declares the model writes,
// so a task notices a changed service or a re-fetched model before sending
// more. The name, the default and the other models are left out. A model that
// is no longer enabled has no digest, so every comparison with a stored one
// fails.
func (s *Server) asrConfigHash(p asr.Provider, model string) string {
	if model == "" || !slices.Contains(p.EnabledModels, model) {
		return ""
	}
	info := p.ModelInfo(model)
	info.Name = ""
	p.Name, p.Revision, p.DefaultModel = "", 0, ""
	p.Models, p.EnabledModels = nil, nil
	p.BaseURL = p.Endpoint(s.cfg.HostProxyAddress())
	return llmValueHash(struct {
		Provider asr.Provider
		Model    asr.Model
	}{p, info})
}

// asrClient reaches only the administrator-configured origin, including its
// private address exception, and refuses every redirect. It follows the LLM
// and ASR proxy route. A transcription
// service answers once a chunk is transcribed, so the header wait is the
// request bound rather than the default.
func (s *Server) asrClient(ctx context.Context, p asr.Provider, timeout time.Duration) (asr.Client, func(), error) {
	base := p.Endpoint(s.cfg.HostProxyAddress())
	route, err := s.aiProxyRoute(ctx, p.DerivesHost())
	if err != nil {
		return asr.Client{}, nil, err
	}
	transport, err := proxiedTransport(route, func(proxy *url.URL) (*outbound.Policy, error) {
		return outbound.NewPolicy([]outbound.Destination{{URL: base, AllowPrivate: true}}, outbound.Options{Proxy: proxy, ResponseHeaderTimeout: timeout})
	})
	if err != nil {
		return asr.Client{}, nil, err
	}
	client := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return asr.Client{HTTP: client, Provider: p, Host: s.cfg.HostProxyAddress()}, func() { closeIdleConnections(transport) }, nil
}

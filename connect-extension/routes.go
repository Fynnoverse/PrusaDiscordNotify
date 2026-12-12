package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

type printerStatus struct {
	ID        string    `json:"id"`
	LastState string    `json:"last_state"`
	LastPost  time.Time `json:"last_post,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	Picture   bool      `json:"picture"`
}

type status struct {
	Version    string          `json:"version"`
	WebhookSet bool            `json:"webhook_set"`
	WebhookOK  bool            `json:"webhook_ok"`
	Language   string          `json:"language"`
	Printers   []printerStatus `json:"printers"`
}

// routes is the module's HTTP surface, see openapi.json. The host has already
// decided that the caller may use the module.
func (n *notifier) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", n.readStatus)
	mux.HandleFunc("POST /test", n.sendTest)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusNotFound, map[string]string{"code": "ROUTE_NOT_FOUND"})
	})
	return mux
}

func (n *notifier) readStatus(w http.ResponseWriter, _ *http.Request) {
	settings := n.current()
	n.mu.Lock()
	out := status{
		Version:    string(release),
		WebhookSet: settings.Webhook != "",
		WebhookOK:  settings.Webhook != "" && checkWebhook(settings.Webhook) == nil,
		Language:   settings.Language,
		Printers:   []printerStatus{},
	}
	for id, m := range n.state.Printers {
		_, picture := n.pictures[id]
		out.Printers = append(out.Printers, printerStatus{
			ID: id, LastState: m.LastState, LastPost: m.LastPost, LastError: m.LastError, Picture: picture,
		})
	}
	n.mu.Unlock()
	sort.Slice(out.Printers, func(i, j int) bool { return out.Printers[i].ID < out.Printers[j].ID })
	answer(w, http.StatusOK, out)
}

func (n *notifier) sendTest(w http.ResponseWriter, r *http.Request) {
	settings := n.current()
	if settings.Webhook == "" {
		answer(w, http.StatusConflict, map[string]string{"code": "NO_WEBHOOK", "detail": "Set the webhook option first."})
		return
	}
	if n.devices == nil {
		answer(w, http.StatusConflict, map[string]string{"code": "NOT_READY", "detail": "The module is still starting."})
		return
	}
	device, err := n.find(r.Context(), r.URL.Query().Get("printer"))
	if err != nil {
		answer(w, http.StatusConflict, map[string]string{"code": "NO_PRINTER", "detail": err.Error()})
		return
	}
	reading := read(device)
	shot := n.picture(r.Context(), settings, reading.ID)
	if err = post(r.Context(), settings, loadTexts(settings.Language), reading, shot); err != nil {
		answer(w, http.StatusConflict, map[string]string{"code": "POST_FAILED", "detail": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func answer(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

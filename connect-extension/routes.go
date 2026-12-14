package main

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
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

// routes is the module's HTTP surface, see openapi.json. The host has decided
// that the caller may use the module; which printers the caller may see is
// asked of the host per request, with the caller's principal.
func (n *notifier) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", acting(n.readStatus))
	mux.HandleFunc("POST /test", acting(n.sendTest))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusNotFound, map[string]string{"code": "ROUTE_NOT_FOUND"})
	})
	return mux
}

// acting refuses a request the host attributed to nobody, and hands the
// principal it did name to the route.
func acting(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal := routesapi.PrincipalOf(r)
		if strings.TrimSpace(principal) == "" {
			answer(w, http.StatusForbidden, map[string]string{"code": "NO_PRINCIPAL", "detail": "The host named no person for this request."})
			return
		}
		next(w, r, principal)
	}
}

// readStatus answers the followed printers the caller may see, and nothing of
// the others.
func (n *notifier) readStatus(w http.ResponseWriter, r *http.Request, principal string) {
	settings := n.current()
	out := status{
		Version:    string(release),
		WebhookSet: settings.Webhook != "",
		WebhookOK:  settings.Webhook != "" && checkWebhook(settings.Webhook) == nil,
		Language:   settings.Language,
		Printers:   []printerStatus{},
	}

	if n.devices != nil {
		devices, err := n.list(r.Context(), principal)
		if err != nil {
			answer(w, http.StatusServiceUnavailable, map[string]string{"code": "LIST_FAILED", "detail": errList.Error()})
			return
		}
		out.Printers = n.statusOf(settings, devices)
	}
	answer(w, http.StatusOK, out)
}

// statusOf is the remembered state of the followed printers among devices.
func (n *notifier) statusOf(settings Settings, devices []deviceapi.Device) []printerStatus {
	printers := []printerStatus{}
	n.mu.Lock()
	for _, device := range devices {
		if device.Retired || !settings.follows(device.ID, device.Name) {
			continue
		}
		m := n.state.Printers[device.ID]
		if m == nil {
			continue
		}
		_, picture := n.pictures[device.ID]
		printers = append(printers, printerStatus{
			ID: device.ID, LastState: m.LastState, LastPost: m.LastPost, LastError: m.LastError, Picture: picture,
		})
	}
	n.mu.Unlock()
	sort.Slice(printers, func(i, j int) bool { return printers[i].ID < printers[j].ID })
	return printers
}

// sendTest posts one printer the caller may see and the printers option
// follows. Any other printer is answered as not found.
func (n *notifier) sendTest(w http.ResponseWriter, r *http.Request, principal string) {
	settings := n.current()
	if settings.Webhook == "" {
		answer(w, http.StatusConflict, map[string]string{"code": "NO_WEBHOOK", "detail": "Set the webhook option first."})
		return
	}
	if n.devices == nil {
		answer(w, http.StatusConflict, map[string]string{"code": "NOT_READY", "detail": "The module is still starting."})
		return
	}
	if wait := n.claimTest(time.Now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		answer(w, http.StatusTooManyRequests, map[string]string{"code": "RATE_LIMITED",
			"detail": "One test post every " + strconv.Itoa(int(testEvery.Seconds())) + " seconds."})
		return
	}
	device, err := n.find(r.Context(), principal, r.URL.Query().Get("printer"))
	if err != nil {
		answer(w, http.StatusConflict, map[string]string{"code": "NO_PRINTER", "detail": err.Error()})
		return
	}
	reading := read(device)

	// One post at a time, as the module's own posts.
	n.posting.Lock()
	defer n.posting.Unlock()
	// The picture is read and asked for as the caller, so the test shows no
	// picture that person may not see.
	shot := n.picture(r.Context(), settings, reading.ID, principal)
	if err = post(r.Context(), settings, loadTexts(settings.Language), reading, shot); err != nil {
		answer(w, http.StatusConflict, map[string]string{"code": "POST_FAILED", "detail": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testEvery is how often POST /test may post, for all callers together.
const testEvery = 10 * time.Second

// claimTest takes the slot for one test post. It answers 0 when the test may
// run, else how long until it may. A test that fails later still used its
// slot, so a caller cannot hammer the host's device list or Discord either.
func (n *notifier) claimTest(now time.Time) time.Duration {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.lastTest.IsZero() {
		if wait := n.lastTest.Add(testEvery).Sub(now); wait > 0 {
			return wait
		}
	}
	n.lastTest = now
	return 0
}

func answer(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

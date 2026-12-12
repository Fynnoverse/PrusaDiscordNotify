package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/storageapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

const (
	// pollEvery is how often every printer is read for the progress and time
	// triggers. State changes and new prints arrive at once as events.
	pollEvery = 15 * time.Second
	// retryAfter is the pause before the event stream is opened again.
	retryAfter = 5 * time.Second
	windowMS   = 1000
	listLimit  = 200
	callWait   = 10 * time.Second
	// pictureDefault is the buffer for a picture whose size the event did not
	// carry.
	pictureDefault = 4 << 20
	stateFile      = "state.json"
	buddy3D        = "com.github.aux.prusa3d.buddy3d-camera"
	kindCamera     = event.Kind("camera")
)

// The events that make a printer be read at once.
//
//nolint:gochecknoglobals // a fixed list.
var watched = []string{
	event.TypeDeviceStateChanged,
	event.TypeDeviceJobStarted,
	event.TypeDeviceJobSettled,
	event.TypeCameraSnapshotCaptured,
}

// memory is what the module remembers of one printer between posts, the
// per-printer form of PrusaDiscordNotify's state.json.
type memory struct {
	LastState    string    `json:"last_state"`
	LastJobID    string    `json:"last_job_id,omitempty"`
	LastProgress float64   `json:"last_progress"`
	LastPostTime time.Time `json:"last_post_time"`
	LastPost     time.Time `json:"last_post,omitempty"`
	LastError    string    `json:"last_error,omitempty"`
}

type saved struct {
	Cursor   string             `json:"cursor,omitempty"`
	Printers map[string]*memory `json:"printers"`
}

// picture is where Connect stored a printer's newest camera picture, as the
// camera.snapshot.captured event says.
type picture struct {
	Camera  string    `json:"camera"`
	Printer string    `json:"printer,omitempty"`
	Storage string    `json:"storage"`
	Path    string    `json:"path"`
	Bytes   int64     `json:"bytes"`
	Taken   time.Time `json:"taken"`
}

type notifier struct {
	mu         sync.Mutex
	settings   Settings
	dataDir    string
	configured chan struct{}
	once       sync.Once

	state    saved
	pictures map[string]picture // by printer id
	kick     chan string
	posting  sync.Mutex

	lastRefusal string // why the last fresh picture failed, "" when it worked

	devices *deviceapi.Client
	files   *storageapi.Client
	calls   *routesapi.Client
}

func newNotifier() *notifier {
	return &notifier{
		configured: make(chan struct{}),
		state:      saved{Printers: map[string]*memory{}},
		pictures:   map[string]picture{},
		kick:       make(chan string, 64),
	}
}

// configure takes the operator's settings. The first call also loads what the
// module remembered and lets run start.
func (n *notifier) configure(settings Settings, dataDir string) {
	n.mu.Lock()
	n.settings = settings
	first := n.dataDir == "" && dataDir != ""
	if first {
		n.dataDir = dataDir
		n.load()
	}
	n.mu.Unlock()
	if settings.Webhook != "" {
		if err := checkWebhook(settings.Webhook); err != nil {
			logf("the webhook is refused: %v", err)
		}
	}
	n.once.Do(func() { close(n.configured) })
}

func (n *notifier) current() Settings {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.settings
}

// run follows the event stream and reads every printer on a timer, until ctx
// ends.
func (n *notifier) run(ctx context.Context, conn *wirerpc.Conn) {
	select {
	case <-ctx.Done():
		return
	case <-n.configured:
	}

	n.devices = deviceapi.NewClient(conn)
	n.files = storageapi.NewClient(conn)
	n.calls = routesapi.NewClient(conn)

	go n.follow(ctx, conn)

	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	n.pollAll(ctx)
	for {
		select {
		case <-ctx.Done():
			n.save()
			return
		case <-ticker.C:
			n.pollAll(ctx)
		case id := <-n.kick:
			n.pollOne(ctx, id)
		}
	}
}

// follow reads the event stream, resuming from the saved cursor.
func (n *notifier) follow(ctx context.Context, conn *wirerpc.Conn) {
	for ctx.Err() == nil {
		n.mu.Lock()
		cursor := n.state.Cursor
		n.mu.Unlock()

		err := busapi.Subscribe(ctx, conn, busapi.SubscribeParams{
			Types:      watched,
			Resume:     cursor,
			IntervalMS: windowMS,
		}, n.window)
		if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			logf("the event stream closed: %v", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(retryAfter):
		}
	}
}

func (n *notifier) window(window busapi.Window) error {
	for _, raw := range window.Events {
		var envelope event.Envelope
		if json.Unmarshal(raw, &envelope) != nil {
			continue
		}
		origin, err := event.ParseOrigin(envelope.Subject)
		if err != nil {
			continue
		}
		switch {
		case envelope.Type == event.TypeCameraSnapshotCaptured && origin.Kind() == kindCamera:
			var shot picture
			if json.Unmarshal(envelope.Data, &shot) == nil && shot.Printer != "" && shot.Path != "" {
				n.mu.Lock()
				if previous, ok := n.pictures[shot.Printer]; !ok || !shot.Taken.Before(previous.Taken) {
					n.pictures[shot.Printer] = shot
				}
				n.mu.Unlock()
			}
		case origin.Kind() == event.KindDevice:
			select {
			case n.kick <- origin.ID():
			default:
			}
		}
	}
	if window.Cursor != "" {
		n.mu.Lock()
		n.state.Cursor = window.Cursor
		n.mu.Unlock()
	}
	return nil
}

func (n *notifier) pollAll(ctx context.Context) {
	page, err := n.devices.List(ctx, deviceapi.ListParams{Limit: listLimit})
	if err != nil {
		if ctx.Err() == nil {
			logf("the printers could not be listed: %v", err)
		}
		return
	}
	for _, device := range page.Items {
		n.consider(ctx, device)
	}
	n.save()
}

func (n *notifier) pollOne(ctx context.Context, id string) {
	device, err := n.find(ctx, id)
	if err != nil {
		return
	}
	n.consider(ctx, device)
	n.save()
}

// find is one printer by id or name, read from the list.
func (n *notifier) find(ctx context.Context, want string) (deviceapi.Device, error) {
	page, err := n.devices.List(ctx, deviceapi.ListParams{Limit: listLimit})
	if err != nil {
		return deviceapi.Device{}, fmt.Errorf("list the printers: %w", err)
	}
	settings := n.current()
	for _, device := range page.Items {
		if device.Retired {
			continue
		}
		if want == "" {
			if settings.follows(device.ID, device.Name) {
				return device, nil
			}
			continue
		}
		if device.ID == want || device.Name == want {
			return device, nil
		}
	}
	return deviceapi.Device{}, errNoPrinter
}

var errNoPrinter = errors.New("no such printer is followed")

// consider decides, as PrusaDiscordNotify's PollPrinterAsync does, whether a
// printer's reading is worth a post, and posts it.
func (n *notifier) consider(ctx context.Context, device deviceapi.Device) {
	settings := n.current()
	if device.Retired || device.Kind != "" && device.Kind != "printer" {
		return
	}
	r := read(device)
	if r.State == "" || !settings.follows(r.ID, r.Name) {
		return
	}
	if r.State == stateBusy || r.State == stateAttention {
		return
	}

	n.mu.Lock()
	m := n.state.Printers[r.ID]
	if m == nil {
		// The first reading of a printer is remembered and not posted, so an
		// install does not post every printer at once.
		m = &memory{}
		n.state.Printers[r.ID] = m
		decide(m, r, settings, time.Now().UTC())
		n.mu.Unlock()
		return
	}
	send := decide(m, r, settings, time.Now().UTC())
	n.mu.Unlock()

	if send {
		n.send(ctx, settings, r)
	}
}

// decide applies PrusaDiscordNotify's triggers to one reading: a post on every
// change of state, on a new print and on a progress that went back, and while
// printing every progress_step percent or time_trigger minutes, but not more
// often than min_post_interval. A print shorter than twice min_post_interval
// posts on progress steps only. It updates m and answers whether to post.
func decide(m *memory, r reading, settings Settings, now time.Time) bool {
	progress := 0.0
	if r.Progress != nil {
		progress = *r.Progress
	}
	if m.LastState == "" {
		m.LastState = r.State
		m.LastJobID = r.JobID
		m.LastProgress = progress
		m.LastPostTime = now
		return false
	}

	send := false
	reset := m.LastState != r.State ||
		(r.JobID != "" && m.LastJobID != "" && r.JobID != m.LastJobID) ||
		(r.JobID != "" && progress < m.LastProgress)
	if reset {
		logf("%s: %s -> %s", r.Name, m.LastState, r.State)
		m.LastState = r.State
		m.LastJobID = r.JobID
		m.LastProgress = progress
		m.LastPostTime = now
		send = true
	} else if r.printing() && r.JobID != "" {
		minInterval := time.Duration(settings.MinPostInterval) * time.Minute
		timeInterval := time.Duration(settings.TimeTrigger) * time.Minute
		switch {
		case m.LastJobID != r.JobID:
			send = true
		default:
			total := 0.0
			if r.TimePrinting != nil && r.TimeRemaining != nil {
				total = *r.TimePrinting + *r.TimeRemaining
			}
			short := total > 0 && time.Duration(total)*time.Second < minInterval*2
			progressDue := progress >= m.LastProgress+settings.ProgressStep-0.01
			if short {
				send = progressDue
			} else {
				buffered := now.Sub(m.LastPostTime) >= minInterval
				timeDue := now.Sub(m.LastPostTime) >= timeInterval
				send = buffered && (progressDue || timeDue)
			}
		}
		if send {
			m.LastJobID = r.JobID
			m.LastProgress = progress
			m.LastPostTime = now
		}
	}
	return send
}

// send posts one reading with the printer's picture and remembers the result.
func (n *notifier) send(ctx context.Context, settings Settings, r reading) {
	if settings.Webhook == "" {
		return
	}
	n.posting.Lock()
	defer n.posting.Unlock()

	shot := n.picture(ctx, settings, r.ID)
	err := post(ctx, settings, loadTexts(settings.Language), r, shot)

	n.mu.Lock()
	if m := n.state.Printers[r.ID]; m != nil {
		if err != nil {
			m.LastError = err.Error()
		} else {
			m.LastError = ""
			m.LastPost = time.Now().UTC()
		}
	}
	n.mu.Unlock()

	if err != nil {
		logf("%s: the post failed: %v", r.Name, err)
	} else {
		logf("%s: posted %s", r.Name, r.State)
	}
}

// picture is the printer's newest stored camera picture, nil when Connect has
// none. With fresh_picture on, a Buddy3D camera is first asked for a new one.
func (n *notifier) picture(ctx context.Context, settings Settings, printer string) []byte {
	n.mu.Lock()
	shot, known := n.pictures[printer]
	n.mu.Unlock()
	if !known {
		return nil
	}

	if settings.FreshPicture != nil && *settings.FreshPicture && settings.PictureWait > 0 {
		if n.askBuddy3D(ctx, shot.Camera) {
			deadline := time.Now().Add(time.Duration(settings.PictureWait) * time.Second)
			for time.Now().Before(deadline) {
				n.mu.Lock()
				newer := n.pictures[printer]
				n.mu.Unlock()
				if newer.Taken.After(shot.Taken) {
					shot = newer
					break
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(250 * time.Millisecond):
				}
			}
		}
	}

	size := int(shot.Bytes)
	if size <= 0 {
		size = pictureDefault
	}
	if size > storageapi.MaxFetchBytes {
		size = storageapi.MaxFetchBytes
	}
	buffer := make([]byte, size)
	read, err := n.files.Fetch(ctx, storageapi.FetchParams{Storage: shot.Storage, Path: shot.Path}, buffer)
	if err != nil && read == 0 {
		logf("the picture %s could not be read: %v", shot.Path, err)
		return nil
	}
	return buffer[:read]
}

// askBuddy3D asks the Buddy3D module for a picture now. It answers false when
// the module is not installed, the camera is not one of its cameras, or the
// module may not operate it; the post then carries the last stored picture.
// A refusal is logged once per kind, so the operator learns why without a line
// on every post.
func (n *notifier) askBuddy3D(ctx context.Context, camera string) bool {
	if camera == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	answer, err := n.calls.Call(ctx, routesapi.CallParams{
		Module: buddy3D,
		Method: "POST",
		Path:   "/cameras/" + url.PathEscape(camera) + "/snapshot",
	})
	switch {
	case err != nil:
		n.refusal("call", fmt.Sprintf("no fresh picture: the Buddy3D module could not be called (%v), using the last picture", err))
		return false
	case answer.Status == 0 || answer.Status/100 == 2:
		n.refusal("", "")
		return true
	case answer.Status == http.StatusForbidden || answer.Status == http.StatusUnauthorized:
		n.refusal("403", "no fresh picture: the Buddy3D module refused (403). Grant this module operate on the "+
			"Buddy3D module and the camera, or switch fresh_picture off; using the last picture")
	default:
		n.refusal(fmt.Sprint(answer.Status), fmt.Sprintf("no fresh picture: the Buddy3D module answered %d, using the last picture", answer.Status))
	}
	return false
}

// refusal logs why a fresh picture failed, once until the reason changes.
func (n *notifier) refusal(kind, message string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if kind == n.lastRefusal {
		return
	}
	n.lastRefusal = kind
	if message != "" {
		logf("%s", message)
	}
}

func (n *notifier) load() {
	raw, err := os.ReadFile(filepath.Join(n.dataDir, stateFile))
	if err != nil {
		return
	}
	var loaded saved
	if json.Unmarshal(raw, &loaded) != nil {
		return
	}
	if loaded.Printers == nil {
		loaded.Printers = map[string]*memory{}
	}
	n.state = loaded
}

func (n *notifier) save() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.dataDir == "" {
		return
	}
	raw, err := json.MarshalIndent(n.state, "", "  ")
	if err != nil {
		return
	}
	target := filepath.Join(n.dataDir, stateFile)
	temporary := target + ".tmp"
	if os.WriteFile(temporary, raw, 0o600) == nil {
		_ = os.Rename(temporary, target)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, name+": "+format+"\n", args...)
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	// maxPicture is the largest picture a post carries. A larger one is left
	// out, so a post stays well inside Discord's upload limit.
	maxPicture = 8 << 20
	stateFile  = "state.json"
	buddy3D    = "com.github.aux.prusa3d.buddy3d-camera"
	kindCamera = event.Kind("camera")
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

	lastRefusal string    // why the last fresh picture failed, "" when it worked
	lastBig     string    // the last picture left out as too large, logged once
	lastConnect string    // why Connect gave no current picture, "" when it did
	lastTest    time.Time // when POST /test last started, for its rate limit

	// The host's services. attach sets them once, before the session serves
	// any request, and nothing changes them afterwards, so the routes read
	// them without the lock: nil means the module is not connected yet.
	devices deviceLister
	files   pictureFetcher
	calls   moduleCaller
}

// The parts of the SDK clients the module uses, so a test can stand in.
type (
	deviceLister interface {
		List(ctx context.Context, params deviceapi.ListParams) (deviceapi.Page, error)
	}
	pictureFetcher interface {
		Fetch(ctx context.Context, params storageapi.FetchParams, p []byte) (int, error)
	}
	moduleCaller interface {
		Call(ctx context.Context, params routesapi.CallParams) (routesapi.Response, error)
	}
)

// attach builds the clients over the session. main calls it before
// conn.Serve, so every route and run see them set and none sees them change.
func (n *notifier) attach(conn *wirerpc.Conn) {
	n.devices = deviceapi.NewClient(conn)
	n.files = storageapi.NewClient(conn)
	n.calls = routesapi.NewClient(conn)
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

	if n.devices == nil {
		logf("the host's clients were not attached")
		return
	}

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
	devices, err := n.list(ctx, "")
	if err != nil {
		if ctx.Err() == nil {
			logf("the printers could not be listed: %v", err)
		}
		return
	}
	listed := make(map[string]bool, len(devices))
	for _, device := range devices {
		listed[device.ID] = true
		n.consider(ctx, device)
	}
	n.forget(listed)
	n.save()
}

// forget drops what the module remembers of printers the full device list no
// longer has, so state.json and the pictures do not keep removed printers.
func (n *notifier) forget(listed map[string]bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id := range n.state.Printers {
		if !listed[id] {
			delete(n.state.Printers, id)
		}
	}
	for id := range n.pictures {
		if !listed[id] {
			delete(n.pictures, id)
		}
	}
}

func (n *notifier) pollOne(ctx context.Context, id string) {
	device, err := n.find(ctx, "", id)
	if err != nil {
		return
	}
	n.consider(ctx, device)
	n.save()
}

// list is every device the principal may view, page by page. An empty
// principal is the module's own work; a route passes the caller's principal,
// so the host answers only the devices that person may see.
func (n *notifier) list(ctx context.Context, principal string) ([]deviceapi.Device, error) {
	var all []deviceapi.Device
	for offset := 0; ; offset += listLimit {
		page, err := n.devices.List(ctx, deviceapi.ListParams{Principal: principal, Limit: listLimit, Offset: offset})
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if len(page.Items) < listLimit || offset+len(page.Items) >= page.Total {
			return all, nil
		}
	}
}

// find is one followed printer by id or name, among the devices the principal
// may view. A printer outside the printers option is never found, also when
// it is asked for by name or id.
func (n *notifier) find(ctx context.Context, principal, want string) (deviceapi.Device, error) {
	devices, err := n.list(ctx, principal)
	if err != nil {
		return deviceapi.Device{}, errList
	}
	settings := n.current()
	for _, device := range devices {
		if device.Retired || !settings.follows(device.ID, device.Name) {
			continue
		}
		if want == "" || device.ID == want || device.Name == want {
			return device, nil
		}
	}
	return deviceapi.Device{}, errNoPrinter
}

var (
	errNoPrinter = errors.New("no such printer is followed")
	errList      = errors.New("the printers could not be listed")
)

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
	// Only a reported progress that went back is a restart: a reading without
	// a progress says nothing about it.
	reset := m.LastState != r.State ||
		(r.JobID != "" && m.LastJobID != "" && r.JobID != m.LastJobID) ||
		(r.JobID != "" && r.Progress != nil && progress < m.LastProgress)
	if reset {
		logf("%q: %q -> %q", r.Name, m.LastState, r.State)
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
			if r.Progress != nil {
				m.LastProgress = progress
			}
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

	shot := n.picture(ctx, settings, r.ID, "")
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
		logf("%q: the post failed: %v", r.Name, err)
	} else {
		logf("%q: posted %q", r.Name, r.State)
	}
}

// picture is the printer's camera picture, nil when Connect has none: the
// current one when a token for Connect is set, else, or when that fails, the
// newest stored one. With fresh_picture on, a Buddy3D camera is first asked for a new one.
// principal is the person a route acts for, empty for the module's own work.
// Only a whole JPEG of at most maxPicture bytes is answered, never part of
// one: anything else is nil, and the post goes out without a picture.
func (n *notifier) picture(ctx context.Context, settings Settings, printer, principal string) []byte {
	if settings.ConnectToken != "" {
		shot, err := n.connectPicture(ctx, settings, printer, principal)
		if err == nil {
			n.connectFailed("")
			return shot
		}
		n.connectFailed(err.Error())
	}

	n.mu.Lock()
	shot, known := n.pictures[printer]
	n.mu.Unlock()
	if !known || n.files == nil {
		return nil
	}

	if settings.FreshPicture != nil && *settings.FreshPicture && settings.PictureWait > 0 {
		if n.askBuddy3D(ctx, shot.Camera, principal) {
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

	if shot.Bytes > maxPicture {
		n.tooBig(shot.Path)
		return nil
	}
	// One byte more than the picture may be is asked for: a read that fills
	// the buffer is a picture larger than it said or than maxPicture, and is
	// not used, so a post never carries a cut picture.
	size := maxPicture + 1
	if shot.Bytes > 0 {
		size = int(shot.Bytes) + 1
	}
	buffer := make([]byte, size)
	read, err := n.files.Fetch(ctx, storageapi.FetchParams{Principal: principal, Storage: shot.Storage, Path: shot.Path}, buffer)
	switch {
	case errors.Is(err, io.EOF) && read < len(buffer):
		// The whole file fitted: Fetch reports the short read as io.EOF.
	case err != nil:
		logf("the picture %q could not be read, posting without it: %v", shot.Path, err)
		return nil
	default:
		n.tooBig(shot.Path)
		return nil
	}
	picture := buffer[:read]
	if read > maxPicture {
		n.tooBig(shot.Path)
		return nil
	}
	if read == 0 || http.DetectContentType(picture) != "image/jpeg" {
		logf("the picture %q is not a JPEG, posting without it", shot.Path)
		return nil
	}
	return picture
}

// tooBig logs a picture left out for its size, once per picture.
func (n *notifier) tooBig(path string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if path == n.lastBig {
		return
	}
	n.lastBig = path
	logf("the picture %q is larger than %d MiB, posting without it", path, maxPicture>>20)
}

// askBuddy3D asks the Buddy3D module for a picture now. It answers false when
// the module is not installed, the host does not let the call through or
// Buddy3D refuses it; the post then carries the last stored picture.
//
// The module's own call names no principal: the host then runs it as this
// module and lets it through on the manifest's calls entry the operator
// approved at install, and Buddy3D's snapshot route checks no rights of its
// own. POST /test passes the caller's principal instead, so that call runs as
// the person and needs their rights on the Buddy3D module.
//
// A refusal is logged once per kind, so the operator learns why without a
// line on every post.
func (n *notifier) askBuddy3D(ctx context.Context, camera, principal string) bool {
	if camera == "" || n.calls == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	answer, err := n.calls.Call(ctx, routesapi.CallParams{
		Module:    buddy3D,
		Principal: principal,
		Method:    "POST",
		Path:      "/cameras/" + url.PathEscape(camera) + "/snapshot",
	})
	const last = ", using the last picture"
	switch {
	case errors.Is(err, routesapi.ErrCallNotDeclared):
		n.refusal("declared", "no fresh picture: the host did not let the call to the Buddy3D module through. Approve "+
			"this module's calls at install (add it again with approve), or switch fresh_picture off"+last)
	case errors.Is(err, routesapi.ErrCallUnavailable):
		n.refusal("unavailable", "no fresh picture: the Buddy3D module is not installed or not running"+last)
	case errors.Is(err, routesapi.ErrCallDenied):
		n.refusal("denied", "no fresh picture: the person who asked for the test post may not operate the Buddy3D module"+last)
	case err != nil:
		n.refusal("call", fmt.Sprintf("no fresh picture: the Buddy3D module could not be called (%v)%s", err, last))
	case answer.Status == 0 || answer.Status/100 == 2:
		n.refusal("", "")
		return true
	case answer.Status == http.StatusForbidden || answer.Status == http.StatusUnauthorized:
		n.refusal("403", fmt.Sprintf("no fresh picture: the Buddy3D module refused the call (%d). Approve this "+
			"module's calls at install, check that Buddy3D knows the camera, or switch fresh_picture off%s",
			answer.Status, last))
	case answer.Status == http.StatusNotFound:
		n.refusal("404", fmt.Sprintf("no fresh picture: the Buddy3D module has no camera %q paired%s", camera, last))
	default:
		n.refusal(fmt.Sprint(answer.Status), fmt.Sprintf("no fresh picture: the Buddy3D module answered %d%s", answer.Status, last))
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
	// 0.1.1 and older kept the raw error, which could quote the webhook URL.
	for _, m := range loaded.Printers {
		if m != nil {
			m.LastError = ""
		}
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

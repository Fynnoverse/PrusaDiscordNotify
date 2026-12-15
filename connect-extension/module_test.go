package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/storageapi"
	"gopkg.in/yaml.v3"
)

// The host refuses a module whose manifest or fragment it cannot parse.
func TestTheManifestParses(t *testing.T) {
	if _, err := manifest.Parse("module.yaml", manifestYAML, yaml.Unmarshal); err != nil {
		t.Fatal(err)
	}
}

func TestTheFragmentParses(t *testing.T) {
	if _, err := routesapi.ParseFragment(openAPI); err != nil {
		t.Fatal(err)
	}
}

func TestEveryLanguageHasEveryKey(t *testing.T) {
	english := loadLang("en")
	for _, language := range []string{"de", "cz", "pl", "lt", "tlh", "sindarin", "goauld"} {
		texts := loadLang(language)
		if len(texts) == 0 {
			t.Fatalf("%s did not load", language)
		}
		for key := range english {
			if _, ok := texts[key]; !ok {
				t.Errorf("%s lacks %s", language, key)
			}
		}
	}
	if got := loadTexts("xx").T("Progress"); got != "Progress" {
		t.Errorf("an unknown language falls back to English, got %q", got)
	}
}

func TestReadTakesTheXBuddyPaths(t *testing.T) {
	tree := map[string]json.RawMessage{
		"/state":                     json.RawMessage(`"PRINTING"`),
		"/job/id":                    json.RawMessage(`42`),
		"/job/path":                  json.RawMessage(`"/usb/benchy.bgcode"`),
		"/job/progress":              json.RawMessage(`37.5`),
		"/job/time_printing":         json.RawMessage(`600`),
		"/job/time_remaining":        json.RawMessage(`3661`),
		"/tools/0/nozzle_temp":       json.RawMessage(`215.2`),
		"/tools/0/print_fan_rpm":     json.RawMessage(`5000`),
		"/temperature/bed":           json.RawMessage(`60`),
		"/temperature/bed_target":    json.RawMessage(`60`),
		"/temperature/nozzle_target": json.RawMessage(`215`),
		"/axis/z":                    json.RawMessage(`1.2`),
	}
	r := read(deviceapi.Device{ID: "p1", Name: "MK4", State: tree})
	if r.State != "PRINTING" || r.JobID != "42" || r.File != "benchy.bgcode" {
		t.Fatalf("read %+v", r)
	}
	if *r.Progress != 37.5 || *r.Nozzle != 215.2 || *r.NozzleTarget != 215 || *r.PrintFan != 5000 {
		t.Fatalf("values %+v", r)
	}
	if r.HotendFan != nil {
		t.Fatal("a value the printer did not report is nil")
	}
	if got := duration(r.TimeRemaining); got != "1:01:01" {
		t.Errorf("duration %q", got)
	}
	if got := duration(ptr(90061)); got != "1:01:01:01" {
		t.Errorf("duration with days %q", got)
	}
	if got := plain(ptr(215.2)); got != "215.2" {
		t.Errorf("plain %q", got)
	}
}

func TestDecide(t *testing.T) {
	settings := Settings{MinPostInterval: 15, TimeTrigger: 5, ProgressStep: 10}
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	printing := func(job string, progress, printed, remaining float64) reading {
		return reading{State: statePrinting, JobID: job, Progress: ptr(progress),
			TimePrinting: ptr(printed), TimeRemaining: ptr(remaining)}
	}
	m := &memory{}

	if decide(m, reading{State: "IDLE"}, settings, start) {
		t.Fatal("the first reading is remembered, not posted")
	}
	if !decide(m, printing("1", 0, 0, 7200), settings, start.Add(time.Minute)) {
		t.Fatal("a change of state posts")
	}
	if decide(m, printing("1", 12, 600, 6600), settings, start.Add(10*time.Minute)) {
		t.Fatal("a progress step inside min_post_interval waits")
	}
	if !decide(m, printing("1", 20, 1000, 6200), settings, start.Add(17*time.Minute)) {
		t.Fatal("after min_post_interval a progress step posts")
	}
	if decide(m, printing("1", 21, 1100, 6100), settings, start.Add(20*time.Minute)) {
		t.Fatal("no step and inside the interval does not post")
	}
	if !decide(m, printing("1", 22, 2000, 5000), settings, start.Add(40*time.Minute)) {
		t.Fatal("the time trigger posts once min_post_interval has passed")
	}
	if !decide(m, printing("2", 1, 10, 7000), settings, start.Add(41*time.Minute)) {
		t.Fatal("a new print posts")
	}
	if !decide(m, reading{State: "FINISHED", JobID: "2", Progress: ptr(100)}, settings, start.Add(3*time.Hour)) {
		t.Fatal("the end of a print posts")
	}

	short := &memory{}
	decide(short, printing("3", 0, 0, 600), settings, start)
	if decide(short, printing("3", 5, 30, 570), settings, start.Add(time.Minute)) {
		t.Fatal("a short print waits for a progress step")
	}
	if !decide(short, printing("3", 10, 60, 540), settings, start.Add(2*time.Minute)) {
		t.Fatal("a short print posts on every progress step")
	}
}

// The webhook path is put together from parts, so no Discord webhook address
// stands in the source.
const hookPath = "/api/" + "webhooks/123/abc_DEF-1"

func TestOnlyDiscordWebhooksAreTaken(t *testing.T) {
	for webhook, ok := range map[string]bool{
		"https://discord.com" + hookPath:         true,
		"https://discordapp.com" + hookPath:      true,
		"https://DISCORD.com" + hookPath:         true,
		"http://discord.com" + hookPath:          false,
		"https://example.com" + hookPath:         false,
		"https://discord.com.evil.net/x":         false,
		"https://ptb.discord.com" + hookPath:     false,
		"https://dİscord.com" + hookPath:         false,
		"https://discord.cöm" + hookPath:         false,
		"https://discordK.com" + hookPath:        false,
		"https://xn--discord-7he.com" + hookPath: false,
	} {
		if got := checkWebhook(webhook) == nil; got != ok {
			t.Errorf("%s: accepted %v", webhook, got)
		}
	}
}

func TestTheWebhookPathAndQueryAreChecked(t *testing.T) {
	base := "https://discord.com"
	for webhook, ok := range map[string]bool{
		base + hookPath:                                  true,
		base + "/api/v10/" + "webhooks/123/abc":          true,
		base + hookPath + "?thread_id=456":               true,
		base + hookPath + "?wait=true":                   true,
		base + hookPath + "?wait=false&thread_id=7":      true,
		base + "/hook/1/abc":                             false,
		base + "/api/" + "webhooks/abc/abc":              false,
		base + "/api/" + "webhooks/123":                  false,
		base + "/api/" + "webhooks/123/abc/slack":        false,
		base + "/api/" + "webhooks/123/abc/github":       false,
		base + "/api/vx/" + "webhooks/123/abc":           false,
		base + "/api/" + "webhooks/123/a%2Fb":            false,
		base + "/api/" + "webhooks/123/a.b":              false,
		base + "/x/api/" + "webhooks/123/abc":            false,
		base + "/api/users/@me":                          false,
		base + hookPath + "?thread_id=abc":               false,
		base + hookPath + "?thread_id=1&thread_id=2":     false,
		base + hookPath + "?wait=yes":                    false,
		base + hookPath + "?redirect=https://e.example/": false,
		base + hookPath + "?":                            false,
		base + hookPath + "#x":                           false,
	} {
		if got := checkWebhook(webhook) == nil; got != ok {
			t.Errorf("%s: accepted %v", webhook, got)
		}
	}
}

func TestPrintersFilter(t *testing.T) {
	s := Settings{Printers: "MK4, abc-123"}
	if !s.follows("x", "mk4") || !s.follows("abc-123", "Core One") || s.follows("y", "XL") {
		t.Fatal("the printers option filters by name or id, ignoring case")
	}
	if !(Settings{}).follows("any", "any") {
		t.Fatal("an empty printers option follows every printer")
	}
}

func ptr(value float64) *float64 { return &value }

func TestARefusalIsLoggedOncePerReason(t *testing.T) {
	n := newNotifier()
	n.refusal("403", "first")
	if n.lastRefusal != "403" {
		t.Fatal("the reason is kept")
	}
	n.refusal("403", "again")
	n.refusal("", "")
	if n.lastRefusal != "" {
		t.Fatal("a picture that worked clears the reason, so the next refusal is logged again")
	}
}

func TestTheWebhookPortMustBe443(t *testing.T) {
	for webhook, ok := range map[string]bool{
		"https://discord.com:443" + hookPath:     true,
		"https://discord.com:8443" + hookPath:    false,
		"https://discord.com:80" + hookPath:      false,
		"https://user:pw@discord.com" + hookPath: false,
	} {
		if got := checkWebhook(webhook) == nil; got != ok {
			t.Errorf("%s: accepted %v", webhook, got)
		}
	}
}

// A failed post never quotes the webhook, which is the secret.
func TestAFailedPostDoesNotQuoteTheWebhook(t *testing.T) {
	const secret = "s3cr3t-token"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	settings := Settings{Webhook: "https://discord.com/api/" + "webhooks/1/" + secret}
	err := post(ctx, settings, loadTexts("en"), reading{Name: "MK4", State: "IDLE"}, nil)
	if err == nil {
		t.Fatal("a canceled post fails")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "discord.com/api") {
		t.Fatalf("the error quotes the webhook: %v", err)
	}
	for _, code := range []int{301, 401, 404, 413, 429, 500} {
		if strings.Contains(refused(code).Error(), secret) {
			t.Fatal("a refusal quotes the webhook")
		}
	}
}

func TestTheClientDoesNotFollowRedirects(t *testing.T) {
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	response, err := discordClient.Post(redirect.URL, "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if followed || response.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("the redirect was followed (status %d)", response.StatusCode)
	}
}

// A request the host attributed to nobody is refused before any printer is read.
func TestTheRoutesNeedAPrincipal(t *testing.T) {
	n := newNotifier()
	for _, route := range []struct{ method, path string }{{"GET", "/status"}, {"POST", "/test?printer=MK4"}} {
		recorder := httptest.NewRecorder()
		n.routes().ServeHTTP(recorder, httptest.NewRequest(route.method, route.path, nil))
		if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), "NO_PRINCIPAL") {
			t.Errorf("%s %s: %d %s", route.method, route.path, recorder.Code, recorder.Body.String())
		}
	}
}

// The status lists only the followed printers among those the caller may see.
func TestTheStatusCoversOnlyTheCallersPrinters(t *testing.T) {
	n := newNotifier()
	n.state.Printers["mine"] = &memory{LastState: "IDLE"}
	n.state.Printers["other"] = &memory{LastState: "PRINTING", LastError: "x"}
	n.state.Printers["unfollowed"] = &memory{LastState: "IDLE"}
	visible := []deviceapi.Device{{ID: "mine", Name: "MK4"}, {ID: "unfollowed", Name: "XL"}}

	got := n.statusOf(Settings{Printers: "MK4"}, visible)
	if len(got) != 1 || got[0].ID != "mine" {
		t.Fatalf("status %+v", got)
	}
}

func TestOldErrorsAreDroppedOnLoad(t *testing.T) {
	dir := t.TempDir()
	raw := `{"printers":{"p1":{"last_state":"IDLE","last_error":"Post \"https://discord.com/api/` +
		`webhooks/1/secret\": EOF"}}}`
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	n := newNotifier()
	n.dataDir = dir
	n.load()
	if n.state.Printers["p1"].LastError != "" {
		t.Fatal("an error kept by an older version is dropped")
	}
}

// --- stand-ins for the host's services ---

type fakeLister struct {
	devices    []deviceapi.Device
	err        error
	principals []string
}

func (f *fakeLister) List(_ context.Context, params deviceapi.ListParams) (deviceapi.Page, error) {
	f.principals = append(f.principals, params.Principal)
	if f.err != nil {
		return deviceapi.Page{}, f.err
	}
	return deviceapi.Page{Items: f.devices, Total: len(f.devices)}, nil
}

// fakeFetcher answers as storageapi.Client.Fetch does: a short read of the
// whole file is io.EOF, a full buffer is no error.
type fakeFetcher struct {
	data      []byte
	err       error
	calls     int
	principal string
}

func (f *fakeFetcher) Fetch(_ context.Context, params storageapi.FetchParams, p []byte) (int, error) {
	f.calls++
	f.principal = params.Principal
	n := copy(p, f.data)
	if f.err != nil {
		return n, f.err
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type fakeCaller struct {
	status    int
	err       error
	principal string
}

func (f *fakeCaller) Call(_ context.Context, params routesapi.CallParams) (routesapi.Response, error) {
	f.principal = params.Principal
	return routesapi.Response{Status: f.status}, f.err
}

// asPerson is a route request as the host hands it over, with a principal.
func asPerson(t *testing.T, method, path, query string) *http.Request {
	t.Helper()
	request, err := routesapi.Request{Method: method, Path: path, Query: query, Principal: "user:1"}.HTTP(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func validWebhook() string { return "https://discord.com" + hookPath }

var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, make([]byte, 64)...)

// --- routes ---

// Before the clients are attached, a test post is answered as not ready.
func TestTheTestPostWaitsForTheClients(t *testing.T) {
	n := newNotifier()
	n.configure(Settings{Webhook: validWebhook()}.normalized(), "")
	recorder := httptest.NewRecorder()
	n.routes().ServeHTTP(recorder, asPerson(t, "POST", "/test", ""))
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "NOT_READY") {
		t.Fatalf("%d %s", recorder.Code, recorder.Body.String())
	}
}

// At most one test post runs every testEvery, whatever became of the last.
func TestTheTestPostIsRateLimited(t *testing.T) {
	n := newNotifier()
	n.configure(Settings{Webhook: validWebhook()}.normalized(), "")
	lister := &fakeLister{err: errors.New("down")}
	n.devices = lister

	first := httptest.NewRecorder()
	n.routes().ServeHTTP(first, asPerson(t, "POST", "/test", "printer=MK4"))
	if first.Code != http.StatusConflict || !strings.Contains(first.Body.String(), "NO_PRINTER") {
		t.Fatalf("first: %d %s", first.Code, first.Body.String())
	}
	if len(lister.principals) == 0 || lister.principals[0] != "user:1" {
		t.Fatalf("the printers are listed as the caller: %v", lister.principals)
	}

	second := httptest.NewRecorder()
	n.routes().ServeHTTP(second, asPerson(t, "POST", "/test", "printer=MK4"))
	if second.Code != http.StatusTooManyRequests || !strings.Contains(second.Body.String(), "RATE_LIMITED") {
		t.Fatalf("second: %d %s", second.Code, second.Body.String())
	}
	if after := second.Header().Get("Retry-After"); after == "" || after == "0" || len(after) > 2 {
		t.Fatalf("Retry-After %q", after)
	}
	if len(lister.principals) != 1 {
		t.Fatal("a refused test does not reach the host")
	}

	if n.claimTest(time.Now().Add(testEvery)) != 0 {
		t.Fatal("after testEvery a test may run again")
	}
}

// --- the post ---

func TestNamesAreEscapedAndMentionsDisabled(t *testing.T) {
	r := reading{Name: "@everyone **big** [x](https://e.example) <@123>", State: statePrinting, File: "_a_`b`|c|~d~#.gcode"}
	embed := embedOf(Settings{}, loadTexts("en"), r, time.Now())
	payload, err := payloadOf(embed, false)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
		AllowedMentions *struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err = json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.AllowedMentions == nil || decoded.AllowedMentions.Parse == nil || len(decoded.AllowedMentions.Parse) != 0 {
		t.Fatalf("allowed_mentions must be {\"parse\": []}: %s", payload)
	}
	title := decoded.Embeds[0].Title
	for _, want := range []string{`\*\*big\*\*`, `\[x\]\(https://e.example\)`, `\<@123\>`} {
		if !strings.Contains(title, want) {
			t.Errorf("title %q lacks %q", title, want)
		}
	}
	description := decoded.Embeds[0].Description
	if !strings.Contains(description, "**\\_a\\_\\`b\\`\\|c\\|\\~d\\~\\#**") {
		t.Errorf("description %q", description)
	}
	if got := escapeMarkdown("- list\nline"); got != `\- list line` {
		t.Errorf("a leading dash and a line break: %q", got)
	}
	if got := escapeMarkdown("> quote"); got != `\> quote` {
		t.Errorf("a leading quote: %q", got)
	}
}

func TestThePostIsCutToDiscordsLimits(t *testing.T) {
	r := reading{Name: strings.Repeat("é", 300), State: statePrinting, File: strings.Repeat("*", 5000)}
	embed := embedOf(Settings{Footer: strings.Repeat("ü", 3000)}, loadTexts("en"), r, time.Now())
	title := embed["title"].(string)
	description := embed["description"].(string)
	footer := embed["footer"].(map[string]string)["text"]
	for part, text := range map[string]struct {
		value string
		limit int
	}{"title": {title, limitTitle}, "description": {description, limitDescription}, "footer": {footer, limitFooter}} {
		if !utf8.ValidString(text.value) || utf8.RuneCountInString(text.value) > text.limit {
			t.Errorf("%s: %d characters, valid %v", part, utf8.RuneCountInString(text.value), utf8.ValidString(text.value))
		}
	}
	if !strings.HasSuffix(description, `\***`) {
		t.Errorf("the cut file name keeps whole escapes and the bold end: %q", description[len(description)-8:])
	}
	for _, f := range embed["fields"].([]field) {
		if utf8.RuneCountInString(f.Name) > limitFieldName || utf8.RuneCountInString(f.Value) > limitFieldValue {
			t.Errorf("field %q too long", f.Name)
		}
	}
	if got := truncate(`ab\*`, 3); got != "ab" {
		t.Errorf("a cut never leaves a lone backslash: %q", got)
	}
	if got := truncate(`ab\\x`, 4); got != `ab\\` {
		t.Errorf("an escaped backslash stays: %q", got)
	}
}

// discordAt sends the module's posts to server for the length of a test. The
// production client and checkWebhook stay as they are; only the transport of
// the test's client is redirected.
func discordAt(t *testing.T, server *httptest.Server) {
	t.Helper()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	saved := discordClient
	discordClient = &http.Client{Transport: redirectTo{target}, CheckRedirect: saved.CheckRedirect}
	t.Cleanup(func() { discordClient = saved })
}

type redirectTo struct{ target *url.URL }

func (r redirectTo) RoundTrip(request *http.Request) (*http.Response, error) {
	out := request.Clone(request.Context())
	out.URL.Scheme, out.URL.Host, out.Host = r.target.Scheme, r.target.Host, r.target.Host
	return http.DefaultTransport.RoundTrip(out)
}

type received struct {
	picture bool
	payload string
}

func recordPosts(t *testing.T, answer func(count int, w http.ResponseWriter)) *[]received {
	t.Helper()
	var posts []received
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			t.Errorf("parse: %v", err)
		}
		_, picture := r.MultipartForm.File["files[0]"]
		posts = append(posts, received{picture: picture, payload: r.FormValue("payload_json")})
		answer(len(posts), w)
	}))
	t.Cleanup(server.Close)
	discordAt(t, server)
	return &posts
}

func TestATooLargePostIsSentAgainWithoutThePicture(t *testing.T) {
	posts := recordPosts(t, func(count int, w http.ResponseWriter) {
		if count == 1 {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	err := post(context.Background(), Settings{Webhook: validWebhook()}, loadTexts("en"), reading{Name: "MK4", State: "IDLE"}, jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if len(*posts) != 2 || !(*posts)[0].picture || (*posts)[1].picture {
		t.Fatalf("posts %+v", *posts)
	}
	if strings.Contains((*posts)[1].payload, "attachment://") {
		t.Fatal("the second post names no picture")
	}
	if !strings.Contains((*posts)[0].payload, `"allowed_mentions":{"parse":[]}`) {
		t.Fatalf("payload %s", (*posts)[0].payload)
	}
}

func TestARateLimitedPostIsRetriedOnceWhenTheWaitIsShort(t *testing.T) {
	posts := recordPosts(t, func(count int, w http.ResponseWriter) {
		if count == 1 {
			w.Header().Set("Retry-After", "0.05")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := post(context.Background(), Settings{Webhook: validWebhook()}, loadTexts("en"), reading{Name: "MK4", State: "IDLE"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(*posts) != 2 {
		t.Fatalf("%d posts", len(*posts))
	}
}

func TestARateLimitedPostFailsWhenTheWaitIsLong(t *testing.T) {
	posts := recordPosts(t, func(_ int, w http.ResponseWriter) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	err := post(context.Background(), Settings{Webhook: validWebhook()}, loadTexts("en"), reading{Name: "MK4", State: "IDLE"}, nil)
	if err == nil || !strings.Contains(err.Error(), "429") || len(*posts) != 1 {
		t.Fatalf("err %v, %d posts", err, len(*posts))
	}
}

// --- pictures ---

func pictureNotifier(shot picture, fetcher *fakeFetcher) *notifier {
	n := newNotifier()
	n.files = fetcher
	n.pictures["p1"] = shot
	return n
}

func TestOnlyAWholeJPEGIsPosted(t *testing.T) {
	off := false
	settings := Settings{FreshPicture: &off}
	ctx := context.Background()

	good := &fakeFetcher{data: jpeg}
	if got := pictureNotifier(picture{Path: "a.jpg", Bytes: int64(len(jpeg))}, good).picture(ctx, settings, "p1", ""); len(got) != len(jpeg) {
		t.Fatalf("a JPEG is posted, got %d bytes", len(got))
	}
	unsized := &fakeFetcher{data: jpeg}
	if got := pictureNotifier(picture{Path: "a.jpg"}, unsized).picture(ctx, settings, "p1", "user:1"); len(got) != len(jpeg) {
		t.Fatalf("a JPEG of unknown size is posted, got %d bytes", len(got))
	}
	if unsized.principal != "user:1" {
		t.Fatal("the picture is read as the principal given")
	}

	png := &fakeFetcher{data: append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)}
	if pictureNotifier(picture{Path: "a.png"}, png).picture(ctx, settings, "p1", "") != nil {
		t.Fatal("a picture that is not a JPEG is left out")
	}

	declared := &fakeFetcher{data: jpeg}
	if pictureNotifier(picture{Path: "big.jpg", Bytes: maxPicture + 1}, declared).picture(ctx, settings, "p1", "") != nil || declared.calls != 0 {
		t.Fatal("a picture declared too large is left out unread")
	}

	grown := &fakeFetcher{data: append(append([]byte{}, jpeg...), make([]byte, 100)...)}
	if pictureNotifier(picture{Path: "a.jpg", Bytes: int64(len(jpeg))}, grown).picture(ctx, settings, "p1", "") != nil {
		t.Fatal("a picture larger than it said is left out, not cut")
	}

	huge := &fakeFetcher{data: append(append([]byte{}, jpeg...), make([]byte, maxPicture)...)}
	if pictureNotifier(picture{Path: "a.jpg"}, huge).picture(ctx, settings, "p1", "") != nil {
		t.Fatal("a picture larger than maxPicture is left out")
	}

	broken := &fakeFetcher{data: jpeg, err: errors.New("stream closed")}
	if pictureNotifier(picture{Path: "a.jpg"}, broken).picture(ctx, settings, "p1", "") != nil {
		t.Fatal("a read that failed half way gives no picture")
	}
}

func TestBuddy3DIsAskedAsThePrincipalGiven(t *testing.T) {
	n := newNotifier()
	caller := &fakeCaller{status: http.StatusAccepted}
	n.calls = caller
	if !n.askBuddy3D(context.Background(), "cam", "") || caller.principal != "" {
		t.Fatal("the module's own call names no principal")
	}
	if !n.askBuddy3D(context.Background(), "cam", "user:1") || caller.principal != "user:1" {
		t.Fatal("a test post asks as the caller")
	}
	caller.status, caller.err = 0, routesapi.ErrCallNotDeclared
	if n.askBuddy3D(context.Background(), "cam", "") || n.lastRefusal != "declared" {
		t.Fatalf("an unapproved calls entry is its own refusal, got %q", n.lastRefusal)
	}
}

// --- state ---

func TestAProgressThatWasNotReportedIsNoRestart(t *testing.T) {
	settings := Settings{MinPostInterval: 15, TimeTrigger: 5, ProgressStep: 10}
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	m := &memory{LastState: statePrinting, LastJobID: "1", LastProgress: 50, LastPostTime: start}
	if decide(m, reading{State: statePrinting, JobID: "1"}, settings, start.Add(time.Minute)) {
		t.Fatal("a reading without progress is not a progress that went back")
	}
	if m.LastProgress != 50 {
		t.Fatalf("the last progress stays, got %v", m.LastProgress)
	}
	if !decide(m, reading{State: statePrinting, JobID: "1", Progress: ptr(5)}, settings, start.Add(2*time.Minute)) {
		t.Fatal("a reported progress that went back posts")
	}
}

func TestPrintersNoLongerListedAreForgotten(t *testing.T) {
	n := newNotifier()
	n.state.Printers["kept"] = &memory{LastState: "IDLE"}
	n.state.Printers["gone"] = &memory{LastState: "IDLE"}
	n.pictures["kept"] = picture{Path: "a"}
	n.pictures["gone"] = picture{Path: "b"}
	n.devices = &fakeLister{devices: []deviceapi.Device{{ID: "kept", Name: "MK4"}}}
	n.pollAll(context.Background())
	if _, ok := n.state.Printers["gone"]; ok {
		t.Fatal("the state of a printer no longer listed is dropped")
	}
	if _, ok := n.pictures["gone"]; ok {
		t.Fatal("the picture of a printer no longer listed is dropped")
	}
	if n.state.Printers["kept"] == nil || n.pictures["kept"].Path != "a" {
		t.Fatal("a listed printer is kept")
	}

	n.devices = &fakeLister{err: errors.New("down")}
	n.pollAll(context.Background())
	if n.state.Printers["kept"] == nil {
		t.Fatal("a failed list forgets nothing")
	}
}

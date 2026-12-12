package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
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

func TestOnlyDiscordWebhooksAreTaken(t *testing.T) {
	for webhook, ok := range map[string]bool{
		"https://discord.com/api/webhooks/1/abc":    true,
		"https://discordapp.com/api/webhooks/1/abc": true,
		"http://discord.com/api/webhooks/1/abc":     false,
		"https://example.com/api/webhooks/1/abc":    false,
		"https://discord.com.evil.net/x":            false,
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

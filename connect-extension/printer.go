package main

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// The printer states PrusaLink and Connect's xBuddy driver report under /state.
const (
	statePrinting  = "PRINTING"
	statePaused    = "PAUSED"
	stateBusy      = "BUSY"
	stateAttention = "ATTENTION"
)

// reading is what one post shows of a printer, read from the state tree the
// device last reported. A value the printer did not report stays nil.
type reading struct {
	ID    string
	Name  string
	State string

	JobID         string
	File          string
	Progress      *float64
	TimePrinting  *float64
	TimeRemaining *float64

	Nozzle, NozzleTarget *float64
	Bed, BedTarget       *float64
	X, Y, Z              *float64
	PrintFan, HotendFan  *float64
}

func (r reading) printing() bool {
	return r.State == statePrinting || r.State == statePaused
}

// read takes the values a post needs from a device record. The paths are the
// ones Connect's xBuddy driver writes; the nozzle and fans of the first head
// sit under /tools/0, and older readings under /temperature.
func read(device deviceapi.Device) reading {
	tree := device.State
	r := reading{
		ID:    device.ID,
		Name:  device.Name,
		State: strings.ToUpper(text(tree, "/state")),
		JobID: text(tree, "/job/id"),
	}
	if r.Name == "" {
		r.Name = device.ID
	}
	if file := text(tree, "/job/path"); file != "" {
		r.File = path.Base(file)
	}
	r.Progress = number(tree, "/job/progress")
	r.TimePrinting = number(tree, "/job/time_printing")
	r.TimeRemaining = number(tree, "/job/time_remaining")
	r.Nozzle = first(tree, "/tools/0/nozzle_temp", "/temperature/nozzle")
	r.NozzleTarget = first(tree, "/tools/0/nozzle_target_temp", "/temperature/nozzle_target")
	r.Bed = number(tree, "/temperature/bed")
	r.BedTarget = number(tree, "/temperature/bed_target")
	r.X = number(tree, "/axis/x")
	r.Y = number(tree, "/axis/y")
	r.Z = number(tree, "/axis/z")
	r.PrintFan = number(tree, "/tools/0/print_fan_rpm")
	r.HotendFan = number(tree, "/tools/0/heatbreak_fan_rpm")
	return r
}

func first(tree map[string]json.RawMessage, keys ...string) *float64 {
	for _, key := range keys {
		if value := number(tree, key); value != nil {
			return value
		}
	}
	return nil
}

// number reads a value that is a JSON number or a number in a string.
func number(tree map[string]json.RawMessage, key string) *float64 {
	raw, ok := tree[key]
	if !ok {
		return nil
	}
	var value float64
	if json.Unmarshal(raw, &value) == nil {
		return &value
	}
	var quoted string
	if json.Unmarshal(raw, &quoted) == nil {
		if parsed, err := strconv.ParseFloat(quoted, 64); err == nil {
			return &parsed
		}
	}
	return nil
}

// text reads a value as text: a string as it is, a number in its JSON form.
func text(tree map[string]json.RawMessage, key string) string {
	raw, ok := tree[key]
	if !ok {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" {
		return ""
	}
	return trimmed
}

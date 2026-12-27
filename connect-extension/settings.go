package main

import "strings"

// Settings is what the operator sets under the instance's config block. The
// keys and defaults are the options in module.yaml.
type Settings struct {
	Webhook         string  `json:"webhook"`
	Language        string  `json:"language"`
	Printers        string  `json:"printers"`
	MinPostInterval int     `json:"min_post_interval"`
	TimeTrigger     int     `json:"time_trigger"`
	ProgressStep    float64 `json:"progress_step"`
	FreshPicture    *bool   `json:"fresh_picture"`
	PictureWait     int     `json:"picture_wait"`
	ConnectURL      string  `json:"connect_url"`
	ConnectToken    string  `json:"connect_token"`
	Footer          string  `json:"footer"`
}

// The defaults of the stand-alone PrusaDiscordNotify, for a value the host
// did not send.
const (
	defaultMinPostInterval = 15
	defaultTimeTrigger     = 5
	defaultProgressStep    = 10.0
	defaultPictureWait     = 4
	maxPictureWait         = 30
	defaultConnectURL      = "http://127.0.0.1:8080"
)

func (s Settings) normalized() Settings {
	s.Webhook = strings.TrimSpace(s.Webhook)
	s.Language = strings.ToLower(strings.TrimSpace(s.Language))
	if s.Language == "" {
		s.Language = "en"
	}
	if s.MinPostInterval <= 0 {
		s.MinPostInterval = defaultMinPostInterval
	}
	if s.TimeTrigger <= 0 {
		s.TimeTrigger = defaultTimeTrigger
	}
	if s.ProgressStep <= 0 {
		s.ProgressStep = defaultProgressStep
	}
	if s.FreshPicture == nil {
		on := true
		s.FreshPicture = &on
	}
	if s.PictureWait < 0 {
		s.PictureWait = defaultPictureWait
	}
	if s.PictureWait > maxPictureWait {
		s.PictureWait = maxPictureWait
	}
	s.ConnectURL = strings.TrimRight(strings.TrimSpace(s.ConnectURL), "/")
	if s.ConnectURL == "" {
		s.ConnectURL = defaultConnectURL
	}
	s.ConnectToken = strings.TrimSpace(s.ConnectToken)
	return s
}

// follows says whether a printer is one the operator asked to post about.
func (s Settings) follows(id, printerName string) bool {
	if strings.TrimSpace(s.Printers) == "" {
		return true
	}
	for _, want := range strings.Split(s.Printers, ",") {
		want = strings.TrimSpace(want)
		if want != "" && (strings.EqualFold(want, id) || strings.EqualFold(want, printerName)) {
			return true
		}
	}
	return false
}

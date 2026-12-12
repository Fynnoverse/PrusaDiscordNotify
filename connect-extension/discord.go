package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	pictureName    = "snapshot.jpg"
	discordTimeout = 30 * time.Second
	errorBodyLimit = 2048
	blank          = "\u200b"
)

// ErrWebhookHost refuses a webhook that is not Discord's, because the module
// declares no other egress.
var ErrWebhookHost = errors.New("the webhook is not a https://discord.com or https://discordapp.com address")

type field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

// checkWebhook accepts only the hosts module.yaml lists under egress.
func checkWebhook(webhook string) error {
	parsed, err := url.Parse(webhook)
	if err != nil || parsed.Scheme != "https" {
		return ErrWebhookHost
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "discord.com", "discordapp.com":
		return nil
	default:
		return ErrWebhookHost
	}
}

// post sends one embed, built as PrusaDiscordNotify builds it, with the
// picture attached when there is one.
func post(ctx context.Context, settings Settings, t texts, r reading, picture []byte) error {
	if err := checkWebhook(settings.Webhook); err != nil {
		return err
	}

	description := ""
	fields := []field{}
	if r.printing() {
		if r.File != "" {
			description = fmt.Sprintf("\n%s:\n**%s**", t.T("PrintingFile"), trimExtension(r.File))
		}
		fields = append(fields,
			field{t.T("Progress"), fmt.Sprintf("%s%%", plain(r.Progress)), true},
			field{t.T("EstimatedTime"), duration(r.TimeRemaining), true},
			field{t.T("RunningTime"), duration(r.TimePrinting), true},
		)
	}
	fields = append(fields,
		field{t.T("NozzleTemp"), fmt.Sprintf("%s/%s°C", plain(r.Nozzle), plain(r.NozzleTarget)), true},
		field{t.T("BedTemp"), fmt.Sprintf("%s/%s°C", plain(r.Bed), plain(r.BedTarget)), true},
		field{blank, blank, true},
	)
	if r.printing() {
		fields = append(fields,
			field{t.T("ZAxis"), plain(r.Z) + "mm", true},
			field{blank, blank, true},
			field{blank, blank, true},
		)
	} else {
		fields = append(fields,
			field{t.T("XAxis"), plain(r.X) + "mm", true},
			field{t.T("YAxis"), plain(r.Y) + "mm", true},
			field{t.T("ZAxis"), plain(r.Z) + "mm", true},
		)
	}
	fields = append(fields,
		field{t.T("PrintFan"), plain(r.PrintFan) + "RPM", true},
		field{t.T("HotendFan"), plain(r.HotendFan) + "RPM", true},
		field{blank, blank, true},
	)

	footer := time.Now().Format("02.01.2006 15:04") + "h"
	if settings.Footer != "" {
		footer += " - " + settings.Footer
	}

	embed := map[string]any{
		"title":       fmt.Sprintf("%s %s %s", r.Name, t.T("PrinterIs"), r.State),
		"description": description,
		"color":       colorOf(r.State),
		"footer":      map[string]string{"text": footer},
		"fields":      fields,
	}
	if len(picture) > 0 {
		embed["image"] = map[string]string{"url": "attachment://" + pictureName}
	}
	payload, err := json.Marshal(map[string]any{"embeds": []any{embed}})
	if err != nil {
		return fmt.Errorf("render the post: %w", err)
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err = form.WriteField("payload_json", string(payload)); err != nil {
		return fmt.Errorf("write the post: %w", err)
	}
	if len(picture) > 0 {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[0]"; filename="%s"`, pictureName))
		header.Set("Content-Type", "image/jpeg")
		part, partErr := form.CreatePart(header)
		if partErr != nil {
			return fmt.Errorf("write the picture: %w", partErr)
		}
		if _, err = part.Write(picture); err != nil {
			return fmt.Errorf("write the picture: %w", err)
		}
	}
	if err = form.Close(); err != nil {
		return fmt.Errorf("write the post: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, discordTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.Webhook, &body)
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("post to Discord: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		answer, _ := io.ReadAll(io.LimitReader(response.Body, errorBodyLimit))
		return fmt.Errorf("Discord answered %d: %s", response.StatusCode, strings.TrimSpace(string(answer)))
	}
	return nil
}

func trimExtension(file string) string {
	return strings.TrimSuffix(strings.TrimSuffix(file, ".bgcode"), ".gcode")
}

// plain writes a value as the C# bot did: no trailing zeros, 0 when unknown.
func plain(value *float64) string {
	if value == nil {
		return "0"
	}
	return strconv.FormatFloat(math.Round(*value*100)/100, 'f', -1, 64)
}

// duration writes seconds like .NET's TimeSpan "g": h:mm:ss, or d:hh:mm:ss.
func duration(seconds *float64) string {
	if seconds == nil || *seconds < 0 {
		return "0:00:00"
	}
	total := int64(*seconds)
	days, rest := total/86400, total%86400
	hours, rest := rest/3600, rest%3600
	minutes, secs := rest/60, rest%60
	if days > 0 {
		return fmt.Sprintf("%d:%02d:%02d:%02d", days, hours, minutes, secs)
	}
	return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
}

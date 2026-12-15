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
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	pictureName    = "snapshot.jpg"
	discordTimeout = 30 * time.Second
	errorBodyLimit = 2048
	blank          = "\u200b"
	// maxRetryAfter is the longest Retry-After of a 429 the post waits for
	// before its one retry. A longer one fails the post.
	maxRetryAfter = 5 * time.Second
)

// Discord's limits for the parts of an embed, in characters.
const (
	limitTitle       = 256
	limitDescription = 4096
	limitFieldName   = 256
	limitFieldValue  = 1024
	limitFooter      = 2048
)

// ErrWebhookHost refuses a webhook that is not a Discord webhook address,
// because the module declares no other egress.
var ErrWebhookHost = errors.New("the webhook is not a Discord webhook address " +
	"(https on port 443, host discord.com or discordapp.com, the webhook's id and token in the path)")

// webhookPath is the path of a Discord webhook: /api, an optional API version,
// then the webhook's numeric id and its token. The pattern is written in two
// literals on purpose; together they check the webhook URL's shape.
var webhookPath = regexp.MustCompile(`^/api(/v\d+)?/` + `webhooks/\d+/[A-Za-z0-9_-]+$`)

// digits is a Discord snowflake, as thread_id carries one.
var digits = regexp.MustCompile(`^\d+$`)

type field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

// checkWebhook accepts only a Discord webhook address on the hosts module.yaml
// lists under egress, over https on port 443, without credentials, with the
// path of a webhook and no query but thread_id and wait.
func checkWebhook(webhook string) error {
	parsed, err := url.Parse(webhook)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Opaque != "" || parsed.Fragment != "" {
		return ErrWebhookHost
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return ErrWebhookHost
	}
	// Refuse any non-ASCII character before comparing: ToLower folds some
	// (U+0130 "İ" to "i", U+212A "K" to "k"), so a look-alike host would pass
	// the comparison while Go connects to its punycode name, which egress does
	// not declare.
	host := parsed.Hostname()
	for i := 0; i < len(host); i++ {
		if host[i] >= 0x80 {
			return ErrWebhookHost
		}
	}
	switch strings.ToLower(host) {
	case "discord.com", "discordapp.com":
	default:
		return ErrWebhookHost
	}
	if !webhookPath.MatchString(parsed.EscapedPath()) {
		return ErrWebhookHost
	}
	if parsed.RawQuery == "" && !parsed.ForceQuery {
		return nil
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) == 0 {
		return ErrWebhookHost
	}
	for key, values := range query {
		if len(values) != 1 {
			return ErrWebhookHost
		}
		switch value := values[0]; key {
		case "thread_id":
			if !digits.MatchString(value) {
				return ErrWebhookHost
			}
		case "wait":
			if value != "true" && value != "false" {
				return ErrWebhookHost
			}
		default:
			return ErrWebhookHost
		}
	}
	return nil
}

// post sends one embed, built as PrusaDiscordNotify builds it, with the
// picture attached when there is one. A post Discord finds too large (413) is
// sent once more without the picture; a rate limited one (429) once more after
// a Retry-After of at most maxRetryAfter.
func post(ctx context.Context, settings Settings, t texts, r reading, picture []byte) error {
	if err := checkWebhook(settings.Webhook); err != nil {
		return err
	}
	embed := embedOf(settings, t, r, time.Now())

	ctx, cancel := context.WithTimeout(ctx, discordTimeout)
	defer cancel()
	waited := false
	for {
		code, retryAfter, err := deliver(ctx, settings.Webhook, embed, picture)
		if err != nil {
			return err
		}
		switch {
		case code/100 == 2:
			return nil
		case code == http.StatusRequestEntityTooLarge && len(picture) > 0:
			logf("%q: Discord found the post too large, posting it without the picture", r.Name)
			picture = nil
		case code == http.StatusTooManyRequests && !waited && retryAfter >= 0 && retryAfter <= maxRetryAfter:
			waited = true
			select {
			case <-ctx.Done():
				return ErrDiscordTimeout
			case <-time.After(retryAfter):
			}
		default:
			return refused(code)
		}
	}
}

// embedOf builds the embed of one reading. The printer and file names are
// escaped, as the operator does not control them, and every part is cut to
// Discord's limits.
func embedOf(settings Settings, t texts, r reading, now time.Time) map[string]any {
	description := ""
	fields := []field{}
	if r.printing() {
		if r.File != "" {
			prefix := fmt.Sprintf("\n%s:\n**", t.T("PrintingFile"))
			room := limitDescription - utf8.RuneCountInString(prefix) - 2
			description = prefix + truncate(escapeMarkdown(trimExtension(r.File)), room) + "**"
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
	for i := range fields {
		fields[i].Name = truncate(fields[i].Name, limitFieldName)
		fields[i].Value = truncate(fields[i].Value, limitFieldValue)
	}

	footer := now.Format("02.01.2006 15:04") + "h"
	if settings.Footer != "" {
		footer += " - " + settings.Footer
	}

	return map[string]any{
		"title":       truncate(fmt.Sprintf("%s %s %s", escapeMarkdown(r.Name), t.T("PrinterIs"), escapeMarkdown(r.State)), limitTitle),
		"description": description,
		"color":       colorOf(r.State),
		"footer":      map[string]string{"text": truncate(footer, limitFooter)},
		"fields":      fields,
	}
}

// payloadOf is the payload_json of a post. allowed_mentions with an empty
// parse list keeps any @everyone, @here, user or role mention in a name from
// pinging anyone.
func payloadOf(embed map[string]any, withPicture bool) ([]byte, error) {
	if withPicture {
		with := make(map[string]any, len(embed)+1)
		for key, value := range embed {
			with[key] = value
		}
		with["image"] = map[string]string{"url": "attachment://" + pictureName}
		embed = with
	}
	return json.Marshal(map[string]any{
		"embeds":           []any{embed},
		"allowed_mentions": map[string][]string{"parse": {}},
	})
}

// deliver sends one post and answers Discord's status and, for a 429, the
// Retry-After it asked for (-1 when it gave none).
func deliver(ctx context.Context, webhook string, embed map[string]any, picture []byte) (int, time.Duration, error) {
	payload, err := payloadOf(embed, len(picture) > 0)
	if err != nil {
		return 0, 0, fmt.Errorf("render the post: %w", err)
	}

	var body bytes.Buffer
	body.Grow(len(payload) + len(picture) + 1024)
	form := multipart.NewWriter(&body)
	if err = form.WriteField("payload_json", string(payload)); err != nil {
		return 0, 0, fmt.Errorf("write the post: %w", err)
	}
	if len(picture) > 0 {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[0]"; filename="%s"`, pictureName))
		header.Set("Content-Type", "image/jpeg")
		part, partErr := form.CreatePart(header)
		if partErr != nil {
			return 0, 0, fmt.Errorf("write the picture: %w", partErr)
		}
		if _, err = part.Write(picture); err != nil {
			return 0, 0, fmt.Errorf("write the picture: %w", err)
		}
	}
	if err = form.Close(); err != nil {
		return 0, 0, fmt.Errorf("write the post: %w", err)
	}

	// No error below quotes the request or its URL: the webhook URL is the
	// secret, and these errors reach the log, state.json and the routes.
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, &body)
	if err != nil {
		return 0, 0, ErrWebhookHost
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := discordClient.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, 0, ErrDiscordTimeout
		}
		return 0, 0, ErrDiscordUnreachable
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, errorBodyLimit))
	return response.StatusCode, retryAfterOf(response.Header.Get("Retry-After")), nil
}

// retryAfterOf reads a Retry-After in seconds, as Discord sends it; -1 when
// there is none or it is not a number.
func retryAfterOf(value string) time.Duration {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || seconds < 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds > 3600 {
		return -1
	}
	return time.Duration(seconds * float64(time.Second))
}

// The errors of a post. They are fixed texts, so none can carry the webhook.
var (
	ErrDiscordTimeout     = errors.New("Discord did not answer in time")
	ErrDiscordUnreachable = errors.New("Discord could not be reached")
)

// refused says why Discord did not take a post, from the status alone.
func refused(code int) error {
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusNotFound:
		return fmt.Errorf("Discord answered %d: the webhook is unknown or was deleted", code)
	case code == http.StatusRequestEntityTooLarge:
		return fmt.Errorf("Discord answered %d: the post is too large", code)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("Discord answered %d: too many posts, rate limited", code)
	case code/100 == 3:
		return fmt.Errorf("Discord answered %d: redirects are not followed", code)
	default:
		return fmt.Errorf("Discord answered %d", code)
	}
}

// discordClient is the module's own client: it never follows a redirect, so a
// post goes only to the host checkWebhook accepted.
//
//nolint:gochecknoglobals // one client for the process.
var discordClient = &http.Client{
	Timeout: discordTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// markdownEscaper puts a backslash before every character Discord reads as
// markdown, and makes line breaks spaces, so a name stays one plain line.
//
//nolint:gochecknoglobals // a fixed table.
var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, `*`, `\*`, `_`, `\_`, "~", `\~`, "`", "\\`", `|`, `\|`,
	`[`, `\[`, `]`, `\]`, `(`, `\(`, `)`, `\)`, `<`, `\<`, `>`, `\>`, `#`, `\#`,
	"\r\n", " ", "\r", " ", "\n", " ",
)

// escapeMarkdown makes a name show as it is written: no markdown, no masked
// link, no mention syntax, no heading or list at the start.
func escapeMarkdown(s string) string {
	s = markdownEscaper.Replace(s)
	if strings.HasPrefix(s, "-") {
		s = `\` + s
	}
	return s
}

// truncate cuts s to at most limit characters, never inside a character, and
// never leaving a lone escaping backslash at the end.
func truncate(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)[:limit]
	trailing := 0
	for i := len(runes) - 1; i >= 0 && runes[i] == '\\'; i-- {
		trailing++
	}
	if trailing%2 == 1 {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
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

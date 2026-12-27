package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxCameraList bounds the camera list read from Connect.
const maxCameraList = 1 << 20

var (
	errNoCamera = errors.New("Connect shows the token no running camera with a still image for this printer")
	errNoFrame  = errors.New("the camera has produced no picture yet")
)

// connectCamera is the part of GET /api/v1/cameras the module reads.
type connectCamera struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Serving  bool   `json:"serving"`
	Snapshot bool   `json:"snapshot"`
}

// connectPicture reads the picture the printer's camera holds now from
// Connect's own API, whatever feeds the camera. A module has no internal call
// for that: the host only hands out the pictures it stored. With fresh_picture
// on, a Buddy3D camera is first asked for a new one.
func (n *notifier) connectPicture(ctx context.Context, settings Settings, printer, principal string) ([]byte, error) {
	raw, err := connectGet(ctx, settings, "/api/v1/cameras?device="+url.QueryEscape(printer), maxCameraList)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []connectCamera `json:"items"`
	}
	if err = json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("the camera list could not be read: %w", err)
	}
	for _, camera := range list.Items {
		if !camera.Serving || !camera.Snapshot {
			continue
		}
		if *settings.FreshPicture && settings.PictureWait > 0 && strings.HasPrefix(camera.Type, buddy3D+"/") &&
			n.askBuddy3D(ctx, camera.Name, principal) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(settings.PictureWait) * time.Second):
			}
		}
		shot, err := connectGet(ctx, settings, "/api/v1/cameras/"+url.PathEscape(camera.Name)+"/snapshot", maxPicture)
		if err != nil {
			return nil, err
		}
		if http.DetectContentType(shot) != "image/jpeg" {
			return nil, errors.New("the camera's picture is not a JPEG")
		}
		return shot, nil
	}
	return nil, errNoCamera
}

// connectGet reads one answer of at most limit bytes. discordClient follows no
// redirect, so the token goes only to the address the operator set.
func connectGet(ctx context.Context, settings Settings, path string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, settings.ConnectURL+path, nil)
	if err != nil {
		return nil, errors.New("connect_url is not a valid address")
	}
	request.Header.Set("Authorization", "Bearer "+settings.ConnectToken)
	answer, err := discordClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = answer.Body.Close() }()
	switch answer.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent:
		return nil, errNoFrame
	default:
		return nil, fmt.Errorf("Connect answered %d", answer.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("Connect's answer is larger than %d MiB", limit>>20)
	}
	return body, nil
}

// connectFailed logs why Connect gave no current picture, once until the
// reason changes. An empty reason means it worked.
func (n *notifier) connectFailed(reason string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if reason == n.lastConnect {
		return
	}
	n.lastConnect = reason
	if reason != "" {
		logf("no current picture from Connect, using the last stored one: %s", reason)
	}
}

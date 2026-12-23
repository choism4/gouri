// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/ios_deploy/mod.rs.

package ios_deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/choism4/gouri/internal/port/handlebars"
)

// DeviceInfo mirrors ios_deploy::DeviceInfo.
type DeviceInfo struct {
	DeviceIdentifier string `json:"DeviceIdentifier"`
	DeviceName       string `json:"DeviceName"`
	ModelArch        string `json:"modelArch"`
	ModelName        string `json:"modelName"`
}

// Event mirrors ios_deploy::Event.
type Event struct {
	Event          string      `json:"Event"`
	Percent        uint32      `json:"percent"`
	OverallPercent uint32      `json:"overall_percent"`
	Path           string      `json:"path"`
	Status         string      `json:"status"`
	Device         *DeviceInfo `json:"Device"`
	Code           uint32      `json:"code"`
}

func (e Event) deviceInfo() *DeviceInfo {
	if e.Event == "DeviceDetected" && e.Device != nil {
		return e.Device
	}
	return nil
}

func decodeStrictDeviceInfo(raw json.RawMessage) (*DeviceInfo, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("expected object for `Device`")
	}
	seen := make(map[string]bool)
	var info DeviceInfo
	var hasID, hasName, hasArch, hasModel bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		switch key {
		case "DeviceIdentifier", "DeviceName", "modelArch", "modelName":
			if seen[key] {
				return nil, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			s, ok := vTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected string for `%s`", key)
			}
			switch key {
			case "DeviceIdentifier":
				info.DeviceIdentifier = s
				hasID = true
			case "DeviceName":
				info.DeviceName = s
				hasName = true
			case "modelArch":
				info.ModelArch = s
				hasArch = true
			case "modelName":
				info.ModelName = s
				hasModel = true
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return nil, fmt.Errorf("expected end of `Device` object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data in `Device` object")
	}
	if !hasID {
		return nil, fmt.Errorf("missing field `DeviceIdentifier`")
	}
	if !hasName {
		return nil, fmt.Errorf("missing field `DeviceName`")
	}
	if !hasArch {
		return nil, fmt.Errorf("missing field `modelArch`")
	}
	if !hasModel {
		return nil, fmt.Errorf("missing field `modelName`")
	}
	return &info, nil
}

func decodeStrictEvent(chunk string) (Event, error) {
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow([]byte(chunk)); err != nil {
		return Event{}, err
	}
	dec := json.NewDecoder(strings.NewReader(chunk))
	tok, err := dec.Token()
	if err != nil {
		return Event{}, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return Event{}, fmt.Errorf("expected object for event")
	}
	seen := make(map[string]bool)
	var ev Event
	var rawDevice json.RawMessage
	var hasEvent, hasDevice bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return Event{}, err
		}
		key, ok := kTok.(string)
		if !ok {
			return Event{}, fmt.Errorf("expected string key")
		}
		switch key {
		case "Event":
			if seen[key] {
				return Event{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return Event{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return Event{}, fmt.Errorf("expected string for `Event`")
			}
			ev.Event = s
			hasEvent = true
		case "Device":
			if seen[key] {
				return Event{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			if err := dec.Decode(&rawDevice); err != nil {
				return Event{}, err
			}
			hasDevice = true
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return Event{}, err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return Event{}, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return Event{}, fmt.Errorf("expected end of event object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return Event{}, fmt.Errorf("trailing data after event object")
	}
	if !hasEvent {
		return Event{}, fmt.Errorf("missing field `Event`")
	}
	if ev.Event == "DeviceDetected" {
		if !hasDevice {
			return Event{}, fmt.Errorf("missing field `Device`")
		}
		info, err := decodeStrictDeviceInfo(rawDevice)
		if err != nil {
			return Event{}, err
		}
		ev.Device = info
	}
	return ev, nil
}

// parseEventList mirrors Event::parse_list (splits concatenated JSON objects on "}{").
func parseEventList(s string) []Event {
	var docs []Event
	parseAndPush := func(chunk string) {
		if chunk == "" {
			return
		}
		ev, err := decodeStrictEvent(chunk)
		if err != nil {
			slog.Error("failed to parse `ios-deploy` event", "error", err, "raw", chunk)
			return
		}
		slog.Debug("parsed `ios-deploy` event", "event", ev.Event)
		docs = append(docs, ev)
	}

	prev := 0
	for {
		idx := strings.Index(s[prev:], "}{")
		if idx < 0 {
			break
		}
		end := prev + idx + 1
		parseAndPush(s[prev:end])
		prev = end
	}
	parseAndPush(s[prev:])
	return docs
}

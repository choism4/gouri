// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/ios_deploy/mod.rs.

package ios_deploy

import (
	"encoding/json"
	"log/slog"
	"strings"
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

// parseEventList mirrors Event::parse_list (splits concatenated JSON objects on "}{").
func parseEventList(s string) []Event {
	var docs []Event
	parseAndPush := func(chunk string) {
		if chunk == "" {
			return
		}
		var ev Event
		if err := json.Unmarshal([]byte(chunk), &ev); err != nil {
			slog.Error("failed to parse `ios-deploy` event", "error", err, "raw", chunk)
			return
		}
		if ev.Event == "DeviceDetected" && ev.Device == nil {
			slog.Error("failed to parse `ios-deploy` event: missing Device field", "raw", chunk)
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

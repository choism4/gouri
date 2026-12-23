// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/device.rs.

package cargomobile2

import (
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// PromptErrorKind tags PromptError.
type PromptErrorKind int

const (
	PromptErrDetectionFailed PromptErrorKind = iota
	PromptErrPromptFailed
	PromptErrNoneDetected
)

// PromptError mirrors cargo_mobile2::device::PromptError.
type PromptError struct {
	Name string
	Kind PromptErrorKind
	Err  error
}

func (e *PromptError) Error() string {
	switch e.Kind {
	case PromptErrDetectionFailed:
		return e.Err.Error()
	case PromptErrPromptFailed:
		return fmt.Sprintf("Failed to prompt for %s device: %v", e.Name, e.Err)
	default:
		return fmt.Sprintf("Failed to prompt for %s device: No connected devices detected", e.Name)
	}
}

func (e *PromptError) Unwrap() error { return e.Err }

func (e *PromptError) Report() util.Report {
	switch e.Kind {
	case PromptErrDetectionFailed:
		return util.ReportError("failed to detect devices", e.Err)
	case PromptErrPromptFailed:
		return util.ReportError(fmt.Sprintf("Failed to prompt for %s device", e.Name), e.Err)
	default:
		return util.ReportError(
			fmt.Sprintf("Failed to prompt for %s device", e.Name),
			fmt.Sprintf("No connected %s devices detected", e.Name),
		)
	}
}

// PromptDevice mirrors the define_device_prompt! macro in src/device.rs.
func PromptDevice[D any](
	name string,
	prompter *util.Prompter,
	listFn func() ([]D, error),
	displayFn func(D) string,
) (D, error) {
	var zero D
	devices, err := listFn()
	if err != nil {
		return zero, &PromptError{Name: name, Kind: PromptErrDetectionFailed, Err: err}
	}
	if len(devices) == 0 {
		return zero, &PromptError{Name: name, Kind: PromptErrNoneDetected}
	}
	idx := 0
	if len(devices) == 1 {
		slog.Info("Detected connected device", "name", displayFn(devices[0]))
	} else {
		choices := make([]string, len(devices))
		for i, d := range devices {
			choices[i] = displayFn(d)
		}
		picked, err := prompter.List(fmt.Sprintf("Detected %s devices", name), choices, "device", nil, "Device")
		if err != nil {
			return zero, &PromptError{Name: name, Kind: PromptErrPromptFailed, Err: err}
		}
		idx = picked
	}
	return devices[idx], nil
}

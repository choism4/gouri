// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/prompt.rs.
// Streams are injected via Prompter so unit tests never read stdin or touch a terminal.

package util

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Prompter performs interactive prompts against injectable In/Out streams.
type Prompter struct {
	In  *bufio.Reader
	Out io.Writer
}

// NewPrompter creates a Prompter backed by r and w.
func NewPrompter(r io.Reader, w io.Writer) *Prompter {
	return &Prompter{In: bufio.NewReader(r), Out: w}
}

// Minimal mirrors cargo_mobile2::util::prompt::minimal.
func (p *Prompter) Minimal(msg string) (string, error) {
	if _, err := fmt.Fprintf(p.Out, "%s: ", msg); err != nil {
		return "", err
	}
	line, err := p.In.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// Default mirrors cargo_mobile2::util::prompt::default.
func (p *Prompter) Default(msg string, defaultVal *string) (string, error) {
	promptMsg := msg
	if defaultVal != nil {
		promptMsg = fmt.Sprintf("%s (%s)", msg, *defaultVal)
	}
	resp, err := p.Minimal(promptMsg)
	if err != nil {
		return "", err
	}
	if resp == "" && defaultVal != nil {
		return *defaultVal, nil
	}
	return resp, nil
}

// YesNo mirrors cargo_mobile2::util::prompt::yes_no.
// Returns (nil, nil) on unrecognized input to match upstream's Option<bool>.
func (p *Prompter) YesNo(msg string, defaultVal *bool) (*bool, error) {
	yn := "[y/n]"
	if defaultVal != nil {
		if *defaultVal {
			yn = "[Y/n]"
		} else {
			yn = "[y/N]"
		}
	}
	resp, err := p.Minimal(fmt.Sprintf("%s %s", msg, yn))
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(resp, "y") {
		v := true
		return &v, nil
	}
	if strings.EqualFold(resp, "n") {
		v := false
		return &v, nil
	}
	if resp == "" {
		return defaultVal, nil
	}
	_, _ = fmt.Fprintln(p.Out, "That was neither a Y nor an N! You're pretty silly.")
	return nil, nil
}

// ListDisplayOnly mirrors cargo_mobile2::util::prompt::list_display_only.
func (p *Prompter) ListDisplayOnly(choices []string) {
	if len(choices) > 0 {
		for i, c := range choices {
			_, _ = fmt.Fprintf(p.Out, "  [%d] %s\n", i, c)
		}
	} else {
		_, _ = fmt.Fprintln(p.Out, "  -- none --")
	}
}

// List mirrors cargo_mobile2::util::prompt::list.
func (p *Prompter) List(header string, choices []string, noun string, alternative *string, msg string) (int, error) {
	_, _ = fmt.Fprintf(p.Out, "%s:\n", header)
	p.ListDisplayOnly(choices)
	if alternative != nil {
		_, _ = fmt.Fprintf(p.Out, "  Enter an index for a %s above, or enter a %s manually.\n", noun, *alternative)
	} else {
		_, _ = fmt.Fprintf(p.Out, "  Enter an index for a %s above.\n", noun)
	}
	var def *string
	if len(choices) == 1 {
		z := "0"
		def = &z
	}
	for {
		resp, err := p.Default(msg, def)
		if err != nil {
			return 0, err
		}
		if resp == "" {
			_, _ = fmt.Fprintln(p.Out, "Not to be pushy, but you need to pick a device.")
			continue
		}
		idx, err := strconv.Atoi(resp)
		if err != nil || idx < 0 {
			_, _ = fmt.Fprintln(p.Out, "Hey, that wasn't a number! You're silly.")
			continue
		}
		if idx < len(choices) {
			return idx, nil
		}
		_, _ = fmt.Fprintln(p.Out, "There's no device with an index that high.")
	}
}

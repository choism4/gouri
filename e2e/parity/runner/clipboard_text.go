package main

import (
	"fmt"
	"sort"
	"strings"
)

type clipboardFormatInfo struct {
	Name   string
	Length int    // -1 means a handle format or unreadable format (see Note)
	Note   string // optional non-byte description (e.g. "handle" or error text)
}

type clipboardSnapshot struct {
	Text    string
	Formats []clipboardFormatInfo
	Seq     uint32
	Owner   string
	OpenBy  string
}

type clipboardOps interface {
	write(text string) (seqAfterWrite uint32, err error)
	read() (clipboardSnapshot, error)
	warn(msg string)
}

func truncateClipboardText(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "..."
}

func emptyAsNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func formatClipboardMismatch(want string, writeSeq uint32, got clipboardSnapshot) string {
	formats := append([]clipboardFormatInfo(nil), got.Formats...)
	sort.Slice(formats, func(i, j int) bool { return formats[i].Name < formats[j].Name })
	parts := make([]string, 0, len(formats))
	for _, f := range formats {
		switch {
		case f.Note != "":
			parts = append(parts, fmt.Sprintf("%s=%s", f.Name, f.Note))
		case f.Length < 0:
			parts = append(parts, fmt.Sprintf("%s=handle", f.Name))
		default:
			parts = append(parts, fmt.Sprintf("%s=%d", f.Name, f.Length))
		}
	}
	formatList := "none"
	if len(parts) > 0 {
		formatList = strings.Join(parts, ", ")
	}
	return fmt.Sprintf(
		"clipboard does not hold the text just put there: got %q (want %q); formats=[%s]; seq_after_write=%d seq_now=%d; owner=%s; open_by=%s",
		truncateClipboardText(got.Text, 80),
		truncateClipboardText(want, 80),
		formatList,
		writeSeq,
		got.Seq,
		emptyAsNone(got.Owner),
		emptyAsNone(got.OpenBy),
	)
}

// setClipboardVerified writes text, reads it back, and retries at most once
// when another process changed the clipboard (sequence number moved on).
func setClipboardVerified(text string, ops clipboardOps) error {
	for attempt := 0; attempt < 2; attempt++ {
		writeSeq, err := ops.write(text)
		if err != nil {
			return err
		}
		got, err := ops.read()
		if err != nil {
			return err
		}
		if got.Text == text {
			return nil
		}
		if attempt == 0 && got.Seq != writeSeq {
			ops.warn(fmt.Sprintf(
				"clipboard: content changed during write (seq %d -> %d, owner=%s, open_by=%s); retrying once",
				writeSeq, got.Seq, emptyAsNone(got.Owner), emptyAsNone(got.OpenBy),
			))
			continue
		}
		return fmt.Errorf("%s", formatClipboardMismatch(text, writeSeq, got))
	}
	return nil
}

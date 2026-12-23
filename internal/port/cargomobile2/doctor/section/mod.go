// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/section/mod.rs.

package section

import (
	"fmt"
	"io"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Label mirrors doctor::section::Label.
type Label int

const (
	LabelVictory Label = iota
	LabelWarning
	LabelError
)

func (l Label) titleSymbol() string {
	if l == LabelError {
		return "!"
	}
	return "✔"
}

func (l Label) itemSymbol() string {
	if l == LabelVictory {
		return "•"
	}
	return "✗"
}

// Item mirrors doctor::section::Item.
type Item struct {
	Label Label
	Msg   string
}

func Victory(msg string) Item { return Item{Label: LabelVictory, Msg: msg} }
func Warning(msg string) Item { return Item{Label: LabelWarning, Msg: msg} }
func Failure(msg string) Item { return Item{Label: LabelError, Msg: msg} }

// ItemFromResult converts a (string, error) pair into a Victory or Failure Item.
func ItemFromResult(msg string, err error) Item {
	if err != nil {
		return Failure(err.Error())
	}
	return Victory(msg)
}

func (i Item) IsWarning() bool { return i.Label == LabelWarning }
func (i Item) IsFailure() bool { return i.Label == LabelError }

// Section mirrors doctor::section::Section.
type Section struct {
	Title string
	Items []Item
}

// NewSection mirrors Section::new.
func NewSection(title string) *Section {
	return &Section{Title: title}
}

func (s *Section) WithItem(item Item) *Section {
	s.Items = append(s.Items, item)
	return s
}

func (s *Section) WithVictory(msg string) *Section {
	return s.WithItem(Victory(msg))
}

func (s *Section) WithFailure(msg string) *Section {
	return s.WithItem(Failure(msg))
}

func (s *Section) WithItems(items []Item) *Section {
	s.Items = append(s.Items, items...)
	return s
}

func (s *Section) WithVictories(msgs []string) *Section {
	for _, m := range msgs {
		s.Items = append(s.Items, Victory(m))
	}
	return s
}

func (s *Section) IsEmpty() bool    { return len(s.Items) == 0 }
func (s *Section) HasError() bool   { return s.anyItem(func(i Item) bool { return i.IsFailure() }) }
func (s *Section) HasWarning() bool { return s.anyItem(func(i Item) bool { return i.IsWarning() }) }

func (s *Section) anyItem(pred func(Item) bool) bool {
	for _, i := range s.Items {
		if pred(i) {
			return true
		}
	}
	return false
}

// Label mirrors Section::label.
func (s *Section) Label() Label {
	if s.HasError() {
		return LabelError
	}
	if s.HasWarning() {
		return LabelWarning
	}
	return LabelVictory
}

// Format renders s cleanly for plain-text output.
func (s *Section) Format(wrapper util.TextWrapper) string {
	var b strings.Builder
	b.WriteByte('\n')
	b.WriteString(wrapper.Fill(fmt.Sprintf("[%s] %s", s.Label().titleSymbol(), s.Title)))
	b.WriteByte('\n')
	bw := util.TextWrapper{
		Width:            wrapper.Width,
		InitialIndent:    "    ",
		SubsequentIndent: "      ",
	}
	for _, item := range s.Items {
		b.WriteString(bw.Fill(fmt.Sprintf("%s %s", item.Label.itemSymbol(), item.Msg)))
		b.WriteByte('\n')
	}
	return b.String()
}

// Print writes s to w.
func (s *Section) Print(wrapper util.TextWrapper, w io.Writer) error {
	_, err := io.WriteString(w, s.Format(wrapper))
	return err
}

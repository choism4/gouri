// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/raw.rs.
// Detect and Prompt are implemented against the QuestionPrompter interface so
// callers/tests do not depend on a terminal library.

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
)

// QuestionPrompter abstracts interactive prompts for Raw::prompt without a terminal library.
type QuestionPrompter interface {
	PromptDefault(msg string, defaultVal *string) (string, error)
}

// DetectOptions supplies host inputs to Detect and Prompt.
// Transliterate optionally plugs in deunicode/english_numbers transliteration
// (not ported in this slice); when nil, defaults to ValidateName(kebab).
type DetectOptions struct {
	Cwd           string
	GitEmail      func() (string, error)
	ListPacks     func() ([]string, error)
	Transliterate func(string) *string
	Out           io.Writer
	Wrapper       util.TextWrapper
}

func defaultTransliterate(s string, fn func(string) *string) *string {
	if fn != nil {
		return fn(s)
	}
	if ok, err := ValidateName(s); err == nil {
		return &ok
	}
	return nil
}

// Detect mirrors Raw::detect in src/config/app/raw.rs.
func Detect(opts DetectOptions) (Raw, error) {
	dirName := filepath.Base(opts.Cwd)
	if opts.Cwd == "" || dirName == "." || dirName == string(filepath.Separator) {
		return Raw{}, fmt.Errorf("Failed to detect default values: Current working directory has no name: %q", opts.Cwd)
	}
	name := defaultTransliterate(heck.ToKebabCase(dirName), opts.Transliterate)
	if name == nil {
		return Raw{}, fmt.Errorf("No app name was detected.")
	}
	dotName := strings.ReplaceAll("."+*name, "-", "_")
	identifier := "com.example" + dotName
	if opts.GitEmail != nil {
		if email, err := opts.GitEmail(); err == nil {
			parts := strings.Split(strings.TrimSpace(email), "@")
			domain := parts[len(parts)-1]
			if domain != "" && !slices.Contains(CommonEmailProviders, domain) && CheckIdentifierSyntax(domain) == nil {
				identifier = util.ReverseDomain(domain) + dotName
			}
		}
	}
	stylized := heck.ToTitleCase(dirName)
	var templatePack *string
	if DefaultTemplatePack != ImpliedTemplatePack {
		tp := DefaultTemplatePack
		templatePack = &tp
	}
	return Raw{
		Name:         *name,
		StylizedName: &stylized,
		Identifier:   identifier,
		TemplatePack: templatePack,
	}, nil
}

// Prompt mirrors Raw::prompt in src/config/app/raw.rs using a QuestionPrompter interface.
func Prompt(opts DetectOptions, p QuestionPrompter) (Raw, error) {
	if p == nil {
		return Raw{}, fmt.Errorf("prompter is required")
	}
	dirName := filepath.Base(opts.Cwd)
	defaultName := defaultTransliterate(heck.ToKebabCase(dirName), opts.Transliterate)
	dotName := ""
	if defaultName != nil {
		dotName = strings.ReplaceAll("."+*defaultName, "-", "_")
	}
	defaultIdent := "com.example" + dotName
	if opts.GitEmail != nil {
		if email, err := opts.GitEmail(); err == nil {
			parts := strings.Split(strings.TrimSpace(email), "@")
			domain := parts[len(parts)-1]
			if domain != "" && !slices.Contains(CommonEmailProviders, domain) && CheckIdentifierSyntax(domain) == nil {
				defaultIdent = util.ReverseDomain(domain) + dotName
			}
		}
	}
	defaultStylized := heck.ToTitleCase(dirName)

	name, err := p.PromptDefault("Project name", defaultName)
	if err != nil {
		return Raw{}, fmt.Errorf("Failed to prompt for name: %w", err)
	}
	stylizedName, err := p.PromptDefault("Stylized name", &defaultStylized)
	if err != nil {
		return Raw{}, fmt.Errorf("Failed to prompt for stylized name: %w", err)
	}
	var identifier string
	for {
		resp, err := p.PromptDefault("Identifier", &defaultIdent)
		if err != nil {
			return Raw{}, fmt.Errorf("Failed to prompt for identifier: %w", err)
		}
		if err := CheckIdentifierSyntax(resp); err == nil {
			identifier = resp
			break
		} else if opts.Out != nil {
			fmt.Fprintln(opts.Out, opts.Wrapper.Fill(fmt.Sprintf("Sorry! %v", err)))
		}
	}
	var packs []string
	if opts.ListPacks != nil {
		packs, err = opts.ListPacks()
		if err != nil {
			return Raw{}, err
		}
	}
	var defaultPackIdx *string
	for i, pack := range packs {
		if pack == DefaultTemplatePack {
			s := strconv.Itoa(i)
			defaultPackIdx = &s
			break
		}
	}
	var chosenPack string
	for {
		idxStr, err := p.PromptDefault("Template pack", defaultPackIdx)
		if err != nil {
			return Raw{}, fmt.Errorf("Failed to prompt for template pack: %w", err)
		}
		if idx, err := strconv.Atoi(idxStr); err == nil && idx >= 0 && idx < len(packs) {
			chosenPack = packs[idx]
			break
		}
		if opts.Out != nil {
			fmt.Fprintln(opts.Out, opts.Wrapper.Fill("Uh-oh, you need to specify a template pack."))
		}
	}
	var templatePack *string
	if chosenPack != ImpliedTemplatePack {
		cp := chosenPack
		templatePack = &cp
	}
	return Raw{
		Name:         name,
		StylizedName: &stylizedName,
		Identifier:   identifier,
		TemplatePack: templatePack,
	}, nil
}

// Raw mirrors cargo_mobile2::config::app::Raw.
type Raw struct {
	Name         string  `json:"name"`
	LibName      *string `json:"lib-name"`
	StylizedName *string `json:"stylized-name"`
	Identifier   string  `json:"identifier"`
	AssetDir     *string `json:"asset-dir"`
	TemplatePack *string `json:"template-pack"`
}

// UnmarshalJSON enforces serde's required non-null kebab-case fields (`name`
// and `identifier`) and exact key casing.
func (r *Raw) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("expected app object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	nameRaw, ok := fields["name"]
	if !ok {
		return fmt.Errorf("missing field `name`")
	}
	if bytes.Equal(bytes.TrimSpace(nameRaw), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `name`")
	}
	if err := json.Unmarshal(nameRaw, &r.Name); err != nil {
		return err
	}
	identRaw, ok := fields["identifier"]
	if !ok {
		return fmt.Errorf("missing field `identifier`")
	}
	if bytes.Equal(bytes.TrimSpace(identRaw), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `identifier`")
	}
	if err := json.Unmarshal(identRaw, &r.Identifier); err != nil {
		return err
	}
	if v, ok := fields["lib-name"]; ok {
		if err := json.Unmarshal(v, &r.LibName); err != nil {
			return err
		}
	}
	if v, ok := fields["stylized-name"]; ok {
		if err := json.Unmarshal(v, &r.StylizedName); err != nil {
			return err
		}
	}
	if v, ok := fields["asset-dir"]; ok {
		if err := json.Unmarshal(v, &r.AssetDir); err != nil {
			return err
		}
	}
	if v, ok := fields["template-pack"]; ok {
		if err := json.Unmarshal(v, &r.TemplatePack); err != nil {
			return err
		}
	}
	return nil
}

package main

import "strings"

// osSet is a bit set of the operating systems an upstream entry is compiled for.
type osSet uint8

const (
	osMacOS osSet = 1 << iota
	osWindows
	osLinux
	osIOS
	osAndroid

	osDesktop = osMacOS | osWindows | osLinux
	osAll     = osDesktop | osIOS | osAndroid
)

var osNames = []struct {
	bit  osSet
	name string
}{{osMacOS, "macos"}, {osWindows, "windows"}, {osLinux, "linux"}, {osIOS, "ios"}, {osAndroid, "android"}}

func (s osSet) String() string {
	var out []string
	for _, o := range osNames {
		if s&o.bit != 0 {
			out = append(out, o.name)
		}
	}
	return strings.Join(out, ",")
}

func parseOSSet(s string) osSet {
	var set osSet
	for _, p := range strings.Split(s, ",") {
		for _, o := range osNames {
			if o.name == p {
				set |= o.bit
			}
		}
	}
	return set
}

// cfgVal is the result of a cfg predicate per OS. can holds the systems on
// which the predicate can be true, must those on which it always is. They
// differ for features and other predicates the OS does not decide, so that
// not(feature = "x") stays possible everywhere.
type cfgVal struct{ can, must osSet }

// inTest says whether cfg(test) holds.
func evalCfg(t []token, inTest bool) cfgVal {
	if len(t) == 0 {
		return cfgVal{osAll, osAll}
	}
	name := t[0].text
	if len(t) >= 2 && t[1].text == "(" {
		args := splitTop(t[2:t[1].match-tokBase(t)], ",")
		switch name {
		case "any":
			v := cfgVal{}
			for _, a := range args {
				x := evalCfg(a, inTest)
				v.can |= x.can
				v.must |= x.must
			}
			return v
		case "all":
			v := cfgVal{osAll, osAll}
			for _, a := range args {
				x := evalCfg(a, inTest)
				v.can &= x.can
				v.must &= x.must
			}
			return v
		case "not":
			x := evalCfg(args[0], inTest)
			return cfgVal{osAll &^ x.must, osAll &^ x.can}
		}
	}
	exact := func(s osSet) cfgVal { return cfgVal{s, s} }
	if len(t) >= 3 && t[1].text == "=" {
		v := strings.Trim(t[2].text, `"`)
		switch name {
		case "target_os":
			return exact(parseOSSet(v)) // the BSDs map to the empty set
		case "target_vendor":
			if v == "apple" {
				return exact(osMacOS | osIOS)
			}
		case "target_family":
			if v == "windows" {
				return exact(osWindows)
			} else if v == "unix" {
				return exact(osAll &^ osWindows)
			}
		}
		return cfgVal{osAll, 0}
	}
	switch name {
	case "windows":
		return exact(osWindows)
	case "unix":
		return exact(osAll &^ osWindows)
	// Aliases set by build scripts: linux and gtk by wry, desktop and mobile
	// by tauri and tauri-runtime-wry.
	case "linux", "gtk":
		return exact(osLinux)
	case "desktop":
		return exact(osDesktop)
	case "mobile":
		return exact(osIOS | osAndroid)
	case "test":
		if inTest {
			return exact(osAll)
		}
		return exact(0)
	case "doc", "docsrs":
		return exact(0)
	}
	return cfgVal{osAll, 0}
}

// tokBase returns the absolute index of t[0]; t[1] must be an open bracket.
// Sub-slices keep the absolute match indexes of the file's token list.
func tokBase(t []token) int {
	depth := 0
	for i := 1; i < len(t); i++ {
		switch t[i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
			if depth == 0 {
				return t[1].match - i
			}
		}
	}
	return 0
}

// splitTop splits t at sep tokens outside any bracket, dropping empty parts.
func splitTop(t []token, sep string) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, k := range t {
		if k.kind != tPunct {
			continue
		}
		switch k.text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		case sep:
			if depth == 0 {
				if i > start {
					out = append(out, t[start:i])
				}
				start = i + 1
			}
		}
	}
	if start < len(t) {
		out = append(out, t[start:])
	}
	return out
}

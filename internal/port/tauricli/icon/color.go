// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/icon.rs (parse_bg_color, android_color).

package icon

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// androidColor formats a color as an Android color resource value (#RRGGBB when
// opaque, #AARRGGBB otherwise). Mirrors src/icon.rs::android_color.
func androidColor(c color.NRGBA) string {
	if c.A == 0xff {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.A, c.R, c.G, c.B)
}

func unitToByte(v float64) uint8 {
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	return uint8(math.Round(v * 255.0))
}

func parseHexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func parseHexByte(hi, lo byte) (uint8, bool) {
	h, ok1 := parseHexNibble(hi)
	l, ok2 := parseHexNibble(lo)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (h << 4) | l, true
}

func parseHexColor(s string) (color.NRGBA, bool) {
	h := strings.TrimPrefix(s, "#")
	switch len(h) {
	case 3:
		r, ok1 := parseHexNibble(h[0])
		g, ok2 := parseHexNibble(h[1])
		b, ok3 := parseHexNibble(h[2])
		if !ok1 || !ok2 || !ok3 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r * 17, G: g * 17, B: b * 17, A: 0xff}, true
	case 4:
		r, ok1 := parseHexNibble(h[0])
		g, ok2 := parseHexNibble(h[1])
		b, ok3 := parseHexNibble(h[2])
		a, ok4 := parseHexNibble(h[3])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r * 17, G: g * 17, B: b * 17, A: a * 17}, true
	case 6:
		r, ok1 := parseHexByte(h[0], h[1])
		g, ok2 := parseHexByte(h[2], h[3])
		b, ok3 := parseHexByte(h[4], h[5])
		if !ok1 || !ok2 || !ok3 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}, true
	case 8:
		r, ok1 := parseHexByte(h[0], h[1])
		g, ok2 := parseHexByte(h[2], h[3])
		b, ok3 := parseHexByte(h[4], h[5])
		a, ok4 := parseHexByte(h[6], h[7])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r, G: g, B: b, A: a}, true
	default:
		return color.NRGBA{}, false
	}
}

func splitColorArgs(inner string) (channels []string, alpha string, hasComma bool, ok bool) {
	inner = strings.TrimSpace(inner)
	if strings.Contains(inner, ",") {
		parts := strings.Split(inner, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) == 3 {
			return parts, "", true, true
		}
		if len(parts) == 4 {
			return parts[:3], parts[3], true, true
		}
		return nil, "", true, false
	}
	if main, a, hasSlash := strings.Cut(inner, "/"); hasSlash {
		if strings.Contains(a, "/") {
			return nil, "", false, false
		}
		inner = strings.TrimSpace(main)
		alpha = strings.TrimSpace(a)
		if alpha == "" {
			return nil, "", false, false
		}
	}
	parts := strings.Fields(inner)
	if len(parts) != 3 {
		return nil, "", false, false
	}
	return parts, alpha, false, true
}

// parseCSSNumber strictly accepts CSS <number> tokens, rejecting Go's
// underscore separators, hex floats, NaN, and Inf.
func parseCSSNumber(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
		if i == len(s) {
			return 0, false
		}
	}
	intDigits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		intDigits++
		i++
	}
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			fracDigits++
			i++
		}
		if fracDigits == 0 {
			return 0, false
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return 0, false
		}
	}
	if i != len(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseAlpha(s string, allowNone bool) (float64, bool) {
	if s == "" {
		return 1, true
	}
	if allowNone && s == "none" {
		return 0, true
	}
	if strings.HasSuffix(s, "%") {
		v, ok := parseCSSNumber(strings.TrimSuffix(s, "%"))
		if !ok {
			return 0, false
		}
		return v / 100.0, true
	}
	return parseCSSNumber(s)
}

func parseRGBComponent(s string, allowNone bool) (val float64, isPercent bool, ok bool) {
	if allowNone && s == "none" {
		return 0, false, true
	}
	if strings.HasSuffix(s, "%") {
		v, ok := parseCSSNumber(strings.TrimSuffix(s, "%"))
		if !ok {
			return 0, true, false
		}
		return v / 100.0, true, true
	}
	v, ok := parseCSSNumber(s)
	if !ok {
		return 0, false, false
	}
	return v / 255.0, false, true
}

func parsePercent(s string, allowNone bool) (float64, bool) {
	if allowNone && s == "none" {
		return 0, true
	}
	if !strings.HasSuffix(s, "%") {
		return 0, false
	}
	v, ok := parseCSSNumber(strings.TrimSuffix(s, "%"))
	if !ok {
		return 0, false
	}
	return v / 100.0, true
}

func parseAngleDegrees(s string, allowNone bool) (float64, bool) {
	if allowNone && s == "none" {
		return 0, true
	}
	scale := 1.0
	switch {
	case strings.HasSuffix(s, "deg"):
		s = strings.TrimSuffix(s, "deg")
	case strings.HasSuffix(s, "grad"):
		s = strings.TrimSuffix(s, "grad")
		scale = 0.9
	case strings.HasSuffix(s, "rad"):
		s = strings.TrimSuffix(s, "rad")
		scale = 180.0 / math.Pi
	case strings.HasSuffix(s, "turn"):
		s = strings.TrimSuffix(s, "turn")
		scale = 360.0
	}
	v, ok := parseCSSNumber(s)
	if !ok {
		return 0, false
	}
	deg := math.Mod(v*scale, 360.0)
	if deg < 0 {
		deg += 360.0
	}
	return deg, true
}

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	if s < 0 {
		s = 0
	} else if s > 1 {
		s = 1
	}
	if l < 0 {
		l = 0
	} else if l > 1 {
		l = 1
	}
	c := (1 - math.Abs(2*l-1)) * s
	hp := h / 60.0
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch {
	case hp < 1:
		r, g, b = c, x, 0
	case hp < 2:
		r, g, b = x, c, 0
	case hp < 3:
		r, g, b = 0, c, x
	case hp < 4:
		r, g, b = 0, x, c
	case hp < 5:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := l - c/2
	return r + m, g + m, b + m
}

func hwbToRGB(h, w, b float64) (float64, float64, float64) {
	if w+b >= 1 {
		gray := w / (w + b)
		return gray, gray, gray
	}
	r, g, bl := hslToRGB(h, 1, 0.5)
	scale := 1 - w - b
	return r*scale + w, g*scale + w, bl*scale + w
}

// parseBGColor parses CSS Color Module Level 4 color strings (hex, named colors,
// transparent, rgb/rgba, hsl/hsla, hwb) matching src/icon.rs::parse_bg_color.
func parseBGColor(raw string) (color.NRGBA, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	invalid := func() (color.NRGBA, error) {
		return color.NRGBA{}, fmt.Errorf("failed to parse color %s: invalid RGBA color", raw)
	}
	if strings.HasPrefix(s, "#") {
		c, ok := parseHexColor(s)
		if !ok {
			return invalid()
		}
		return c, nil
	}
	if c, ok := cssNamedColors[s]; ok {
		return c, nil
	}
	open := strings.IndexByte(s, '(')
	if open > 0 && strings.HasSuffix(s, ")") {
		// CSS forbids whitespace between function name and '('.
		fn := s[:open]
		inner := s[open+1 : len(s)-1]
		channels, alphaStr, hasComma, ok := splitColorArgs(inner)
		if !ok {
			return invalid()
		}
		allowNone := !hasComma
		a, ok := parseAlpha(alphaStr, allowNone)
		if !ok {
			return invalid()
		}
		switch fn {
		case "rgb", "rgba":
			r, p1, ok1 := parseRGBComponent(channels[0], allowNone)
			g, p2, ok2 := parseRGBComponent(channels[1], allowNone)
			b, p3, ok3 := parseRGBComponent(channels[2], allowNone)
			if !ok1 || !ok2 || !ok3 {
				return invalid()
			}
			// Legacy comma syntax forbids mixing numbers and percentages.
			if hasComma && !(p1 == p2 && p2 == p3) {
				return invalid()
			}
			return color.NRGBA{R: unitToByte(r), G: unitToByte(g), B: unitToByte(b), A: unitToByte(a)}, nil
		case "hsl", "hsla":
			h, ok1 := parseAngleDegrees(channels[0], allowNone)
			sat, ok2 := parsePercent(channels[1], allowNone)
			lit, ok3 := parsePercent(channels[2], allowNone)
			if !ok1 || !ok2 || !ok3 {
				return invalid()
			}
			r, g, b := hslToRGB(h, sat, lit)
			return color.NRGBA{R: unitToByte(r), G: unitToByte(g), B: unitToByte(b), A: unitToByte(a)}, nil
		case "hwb":
			if hasComma {
				return invalid()
			}
			h, ok1 := parseAngleDegrees(channels[0], true)
			w, ok2 := parsePercent(channels[1], true)
			bl, ok3 := parsePercent(channels[2], true)
			if !ok1 || !ok2 || !ok3 {
				return invalid()
			}
			r, g, b := hwbToRGB(h, w, bl)
			return color.NRGBA{R: unitToByte(r), G: unitToByte(g), B: unitToByte(b), A: unitToByte(a)}, nil
		}
	}
	return invalid()
}

var cssNamedColors = map[string]color.NRGBA{
	"transparent":          {0x00, 0x00, 0x00, 0x00},
	"aliceblue":            {0xf0, 0xf8, 0xff, 0xff},
	"antiquewhite":         {0xfa, 0xeb, 0xd7, 0xff},
	"aqua":                 {0x00, 0xff, 0xff, 0xff},
	"aquamarine":           {0x7f, 0xff, 0xd4, 0xff},
	"azure":                {0xf0, 0xff, 0xff, 0xff},
	"beige":                {0xf5, 0xf5, 0xdc, 0xff},
	"bisque":               {0xff, 0xe4, 0xc4, 0xff},
	"black":                {0x00, 0x00, 0x00, 0xff},
	"blanchedalmond":       {0xff, 0xeb, 0xcd, 0xff},
	"blue":                 {0x00, 0x00, 0xff, 0xff},
	"blueviolet":           {0x8a, 0x2b, 0xe2, 0xff},
	"brown":                {0xa5, 0x2a, 0x2a, 0xff},
	"burlywood":            {0xde, 0xb8, 0x87, 0xff},
	"cadetblue":            {0x5f, 0x9e, 0xa0, 0xff},
	"chartreuse":           {0x7f, 0xff, 0x00, 0xff},
	"chocolate":            {0xd2, 0x69, 0x1e, 0xff},
	"coral":                {0xff, 0x7f, 0x50, 0xff},
	"cornflowerblue":       {0x64, 0x95, 0xed, 0xff},
	"cornsilk":             {0xff, 0xf8, 0xdc, 0xff},
	"crimson":              {0xdc, 0x14, 0x3c, 0xff},
	"cyan":                 {0x00, 0xff, 0xff, 0xff},
	"darkblue":             {0x00, 0x00, 0x8b, 0xff},
	"darkcyan":             {0x00, 0x8b, 0x8b, 0xff},
	"darkgoldenrod":        {0xb8, 0x86, 0x0b, 0xff},
	"darkgray":             {0xa9, 0xa9, 0xa9, 0xff},
	"darkgreen":            {0x00, 0x64, 0x00, 0xff},
	"darkgrey":             {0xa9, 0xa9, 0xa9, 0xff},
	"darkkhaki":            {0xbd, 0xb7, 0x6b, 0xff},
	"darkmagenta":          {0x8b, 0x00, 0x8b, 0xff},
	"darkolivegreen":       {0x55, 0x6b, 0x2f, 0xff},
	"darkorange":           {0xff, 0x8c, 0x00, 0xff},
	"darkorchid":           {0x99, 0x32, 0xcc, 0xff},
	"darkred":              {0x8b, 0x00, 0x00, 0xff},
	"darksalmon":           {0xe9, 0x96, 0x7a, 0xff},
	"darkseagreen":         {0x8f, 0xbc, 0x8f, 0xff},
	"darkslateblue":        {0x48, 0x3d, 0x8b, 0xff},
	"darkslategray":        {0x2f, 0x4f, 0x4f, 0xff},
	"darkslategrey":        {0x2f, 0x4f, 0x4f, 0xff},
	"darkturquoise":        {0x00, 0xce, 0xd1, 0xff},
	"darkviolet":           {0x94, 0x00, 0xd3, 0xff},
	"deeppink":             {0xff, 0x14, 0x93, 0xff},
	"deepskyblue":          {0x00, 0xbf, 0xff, 0xff},
	"dimgray":              {0x69, 0x69, 0x69, 0xff},
	"dimgrey":              {0x69, 0x69, 0x69, 0xff},
	"dodgerblue":           {0x1e, 0x90, 0xff, 0xff},
	"firebrick":            {0xb2, 0x22, 0x22, 0xff},
	"floralwhite":          {0xff, 0xfa, 0xf0, 0xff},
	"forestgreen":          {0x22, 0x8b, 0x22, 0xff},
	"fuchsia":              {0xff, 0x00, 0xff, 0xff},
	"gainsboro":            {0xdc, 0xdc, 0xdc, 0xff},
	"ghostwhite":           {0xf8, 0xf8, 0xff, 0xff},
	"gold":                 {0xff, 0xd7, 0x00, 0xff},
	"goldenrod":            {0xda, 0xa5, 0x20, 0xff},
	"gray":                 {0x80, 0x80, 0x80, 0xff},
	"green":                {0x00, 0x80, 0x00, 0xff},
	"greenyellow":          {0xad, 0xff, 0x2f, 0xff},
	"grey":                 {0x80, 0x80, 0x80, 0xff},
	"honeydew":             {0xf0, 0xff, 0xf0, 0xff},
	"hotpink":              {0xff, 0x69, 0xb4, 0xff},
	"indianred":            {0xcd, 0x5c, 0x5c, 0xff},
	"indigo":               {0x4b, 0x00, 0x82, 0xff},
	"ivory":                {0xff, 0xff, 0xf0, 0xff},
	"khaki":                {0xf0, 0xe6, 0x8c, 0xff},
	"lavender":             {0xe6, 0xe6, 0xfa, 0xff},
	"lavenderblush":        {0xff, 0xf0, 0xf5, 0xff},
	"lawngreen":            {0x7c, 0xfc, 0x00, 0xff},
	"lemonchiffon":         {0xff, 0xfa, 0xcd, 0xff},
	"lightblue":            {0xad, 0xd8, 0xe6, 0xff},
	"lightcoral":           {0xf0, 0x80, 0x80, 0xff},
	"lightcyan":            {0xe0, 0xff, 0xff, 0xff},
	"lightgoldenrodyellow": {0xfa, 0xfa, 0xd2, 0xff},
	"lightgray":            {0xd3, 0xd3, 0xd3, 0xff},
	"lightgreen":           {0x90, 0xee, 0x90, 0xff},
	"lightgrey":            {0xd3, 0xd3, 0xd3, 0xff},
	"lightpink":            {0xff, 0xb6, 0xc1, 0xff},
	"lightsalmon":          {0xff, 0xa0, 0x7a, 0xff},
	"lightseagreen":        {0x20, 0xb2, 0xaa, 0xff},
	"lightskyblue":         {0x87, 0xce, 0xfa, 0xff},
	"lightslategray":       {0x77, 0x88, 0x99, 0xff},
	"lightslategrey":       {0x77, 0x88, 0x99, 0xff},
	"lightsteelblue":       {0xb0, 0xc4, 0xde, 0xff},
	"lightyellow":          {0xff, 0xff, 0xe0, 0xff},
	"lime":                 {0x00, 0xff, 0x00, 0xff},
	"limegreen":            {0x32, 0xcd, 0x32, 0xff},
	"linen":                {0xfa, 0xf0, 0xe6, 0xff},
	"magenta":              {0xff, 0x00, 0xff, 0xff},
	"maroon":               {0x80, 0x00, 0x00, 0xff},
	"mediumaquamarine":     {0x66, 0xcd, 0xaa, 0xff},
	"mediumblue":           {0x00, 0x00, 0xcd, 0xff},
	"mediumorchid":         {0xba, 0x55, 0xd3, 0xff},
	"mediumpurple":         {0x93, 0x70, 0xdb, 0xff},
	"mediumseagreen":       {0x3c, 0xb3, 0x71, 0xff},
	"mediumslateblue":      {0x7b, 0x68, 0xee, 0xff},
	"mediumspringgreen":    {0x00, 0xfa, 0x9a, 0xff},
	"mediumturquoise":      {0x48, 0xd1, 0xcc, 0xff},
	"mediumvioletred":      {0xc7, 0x15, 0x85, 0xff},
	"midnightblue":         {0x19, 0x19, 0x70, 0xff},
	"mintcream":            {0xf5, 0xff, 0xfa, 0xff},
	"mistyrose":            {0xff, 0xe4, 0xe1, 0xff},
	"moccasin":             {0xff, 0xe4, 0xb5, 0xff},
	"navajowhite":          {0xff, 0xde, 0xad, 0xff},
	"navy":                 {0x00, 0x00, 0x80, 0xff},
	"oldlace":              {0xfd, 0xf5, 0xe6, 0xff},
	"olive":                {0x80, 0x80, 0x00, 0xff},
	"olivedrab":            {0x6b, 0x8e, 0x23, 0xff},
	"orange":               {0xff, 0xa5, 0x00, 0xff},
	"orangered":            {0xff, 0x45, 0x00, 0xff},
	"orchid":               {0xda, 0x70, 0xd6, 0xff},
	"palegoldenrod":        {0xee, 0xe8, 0xaa, 0xff},
	"palegreen":            {0x98, 0xfb, 0x98, 0xff},
	"paleturquoise":        {0xaf, 0xee, 0xee, 0xff},
	"palevioletred":        {0xdb, 0x70, 0x93, 0xff},
	"papayawhip":           {0xff, 0xef, 0xd5, 0xff},
	"peachpuff":            {0xff, 0xda, 0xb9, 0xff},
	"peru":                 {0xcd, 0x85, 0x3f, 0xff},
	"pink":                 {0xff, 0xc0, 0xcb, 0xff},
	"plum":                 {0xdd, 0xa0, 0xdd, 0xff},
	"powderblue":           {0xb0, 0xe0, 0xe6, 0xff},
	"purple":               {0x80, 0x00, 0x80, 0xff},
	"rebeccapurple":        {0x66, 0x33, 0x99, 0xff},
	"red":                  {0xff, 0x00, 0x00, 0xff},
	"rosybrown":            {0xbc, 0x8f, 0x8f, 0xff},
	"royalblue":            {0x41, 0x69, 0xe1, 0xff},
	"saddlebrown":          {0x8b, 0x45, 0x13, 0xff},
	"salmon":               {0xfa, 0x80, 0x72, 0xff},
	"sandybrown":           {0xf4, 0xa4, 0x60, 0xff},
	"seagreen":             {0x2e, 0x8b, 0x57, 0xff},
	"seashell":             {0xff, 0xf5, 0xee, 0xff},
	"sienna":               {0xa0, 0x52, 0x2d, 0xff},
	"silver":               {0xc0, 0xc0, 0xc0, 0xff},
	"skyblue":              {0x87, 0xce, 0xeb, 0xff},
	"slateblue":            {0x6a, 0x5a, 0xcd, 0xff},
	"slategray":            {0x70, 0x80, 0x90, 0xff},
	"slategrey":            {0x70, 0x80, 0x90, 0xff},
	"snow":                 {0xff, 0xfa, 0xfa, 0xff},
	"springgreen":          {0x00, 0xff, 0x7f, 0xff},
	"steelblue":            {0x46, 0x82, 0xb4, 0xff},
	"tan":                  {0xd2, 0xb4, 0x8c, 0xff},
	"teal":                 {0x00, 0x80, 0x80, 0xff},
	"thistle":              {0xd8, 0xbf, 0xd8, 0xff},
	"tomato":               {0xff, 0x63, 0x47, 0xff},
	"turquoise":            {0x40, 0xe0, 0xd0, 0xff},
	"violet":               {0xee, 0x82, 0xee, 0xff},
	"wheat":                {0xf5, 0xde, 0xb3, 0xff},
	"white":                {0xff, 0xff, 0xff, 0xff},
	"whitesmoke":           {0xf5, 0xf5, 0xf5, 0xff},
	"yellow":               {0xff, 0xff, 0x00, 0xff},
	"yellowgreen":          {0x9a, 0xcd, 0x32, 0xff},
}

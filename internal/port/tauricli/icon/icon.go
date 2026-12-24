// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/icon.rs.
//
// Scope:
//   - Complete pure-Go stdlib translation of the PNG path, manifest handling,
//     CSS background color parsing, fit cover/contain, premultiplied Lanczos3
//     resize, content_bounds/resize_asset, appx, icns, ico, desktop PNG, iOS
//     AppIcon set, Android mipmaps/adaptive XML/round masks, and custom --png.
//   - SVG input (resvg/usvg/tiny-skia/fontdb) is NOT translated yet; SVGSource
//     preserves the upstream Source enum shape so SVG can be added later without
//     rework, and readSource returns an explicit unsupported error for .svg.

// Package icon implements `tauri icon` from tauri-cli 2.12.6 src/icon.rs.
package icon

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed icns.json
var icnsEntriesJSON []byte

// ErrSVGUnsupported is returned when an .svg icon source is supplied.
var ErrSVGUnsupported = errors.New("SVG input is not supported yet; provide a square PNG with transparency")

// Fit selects how a non-square source image is fitted into a square icon canvas.
type Fit int

const (
	FitNone Fit = iota
	FitCover
	FitContain
)

func (f Fit) String() string {
	switch f {
	case FitCover:
		return "Cover"
	case FitContain:
		return "Contain"
	default:
		return "None"
	}
}

// Options mirrors struct Options in src/icon.rs.
type Options struct {
	Input    string
	Output   string
	PNG      []uint32
	IOSColor string
	Fit      Fit
}

// Manifest mirrors struct Manifest in src/icon.rs.
type Manifest struct {
	Default           string   `json:"default"`
	BGColor           *string  `json:"bg_color"`
	AndroidBG         *string  `json:"android_bg"`
	AndroidFG         *string  `json:"android_fg"`
	AndroidMonochrome *string  `json:"android_monochrome"`
	AndroidFGScale    *float32 `json:"android_fg_scale"`
}

// Source mirrors enum Source in src/icon.rs so an SVG renderer (resvg/usvg) can
// be plugged in later without changing callers.
type Source interface {
	isIconSource()
	dimensions() (int, int)
	resizeExact(size int) (*image.NRGBA, error)
}

// RasterSource wraps an RGBA image source.
type RasterSource struct {
	Img *image.NRGBA
}

func (RasterSource) isIconSource()            {}
func (s RasterSource) dimensions() (int, int) { return s.Img.Bounds().Dx(), s.Img.Bounds().Dy() }
func (s RasterSource) resizeExact(size int) (*image.NRGBA, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid icon size %dx%d", size, size)
	}
	return resizeImage(s.Img, size, size), nil
}

// SVGSource reserves the upstream Source::Svg variant until resvg/usvg is ported.
type SVGSource struct {
	Path string
	Fit  Fit
}

func (SVGSource) isIconSource()          {}
func (SVGSource) dimensions() (int, int) { return 0, 0 }
func (SVGSource) resizeExact(int) (*image.NRGBA, error) {
	return nil, ErrSVGUnsupported
}

// ParseOptions parses CLI arguments mirroring clap Options in src/icon.rs.
func ParseOptions(args []string) (Options, error) {
	opts := Options{
		Input:    "./app-icon.png",
		IOSColor: "#fff",
	}
	positionalSet := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		nextVal := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("a value is required for '%s' but none was supplied", name)
			}
			i++
			return args[i], nil
		}
		switch {
		case arg == "-o" || arg == "--output":
			v, err := nextVal(arg)
			if err != nil {
				return Options{}, err
			}
			opts.Output = v
		case strings.HasPrefix(arg, "--output="):
			opts.Output = strings.TrimPrefix(arg, "--output=")
		case arg == "-p" || arg == "--png":
			v, err := nextVal(arg)
			if err != nil {
				return Options{}, err
			}
			sizes, err := parsePNGSizes(v)
			if err != nil {
				return Options{}, err
			}
			opts.PNG = append(opts.PNG, sizes...)
		case strings.HasPrefix(arg, "--png="):
			sizes, err := parsePNGSizes(strings.TrimPrefix(arg, "--png="))
			if err != nil {
				return Options{}, err
			}
			opts.PNG = append(opts.PNG, sizes...)
		case arg == "--ios-color":
			v, err := nextVal(arg)
			if err != nil {
				return Options{}, err
			}
			opts.IOSColor = v
		case strings.HasPrefix(arg, "--ios-color="):
			opts.IOSColor = strings.TrimPrefix(arg, "--ios-color=")
		case arg == "--fit":
			v, err := nextVal(arg)
			if err != nil {
				return Options{}, err
			}
			fit, err := parseFit(v)
			if err != nil {
				return Options{}, err
			}
			opts.Fit = fit
		case strings.HasPrefix(arg, "--fit="):
			fit, err := parseFit(strings.TrimPrefix(arg, "--fit="))
			if err != nil {
				return Options{}, err
			}
			opts.Fit = fit
		case strings.HasPrefix(arg, "-"):
			return Options{}, fmt.Errorf("unexpected argument '%s' found", arg)
		default:
			if positionalSet {
				return Options{}, fmt.Errorf("unexpected argument '%s' found", arg)
			}
			opts.Input = arg
			positionalSet = true
		}
	}
	return opts, nil
}

func parsePNGSizes(raw string) ([]uint32, error) {
	if raw == "" {
		return nil, errors.New("PNG icon sizes must be greater than 0")
	}
	parts := strings.Split(raw, ",")
	out := make([]uint32, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.ParseUint(strings.TrimSpace(p), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid PNG icon size %q: %w", p, err)
		}
		out = append(out, uint32(n))
	}
	return out, nil
}

func parseFit(s string) (Fit, error) {
	switch s {
	case "cover":
		return FitCover, nil
	case "contain":
		return FitContain, nil
	default:
		return FitNone, fmt.Errorf("invalid value '%s' for '--fit' [possible values: cover, contain]", s)
	}
}

// u16ToU8 matches image 0.25.10 FromPrimitive<u16> for u8 (src/color.rs:549):
// rounded division (c16 + 128) / 257 instead of Go's truncating c16 >> 8.
func u16ToU8(c uint16) uint8 {
	return uint8((uint32(c) + 128) / 257)
}

func toNRGBA(img image.Image) *image.NRGBA {
	switch n := img.(type) {
	case *image.NRGBA:
		b := n.Bounds()
		if b.Min.X == 0 && b.Min.Y == 0 {
			return n
		}
	case *image.NRGBA64:
		b := n.Bounds()
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				c := n.NRGBA64At(b.Min.X+x, b.Min.Y+y)
				o := y*dst.Stride + x*4
				dst.Pix[o+0] = u16ToU8(c.R)
				dst.Pix[o+1] = u16ToU8(c.G)
				dst.Pix[o+2] = u16ToU8(c.B)
				dst.Pix[o+3] = u16ToU8(c.A)
			}
		}
		return dst
	case *image.RGBA64:
		// image/png returns *image.RGBA64 for opaque 16-bit RGB (cbTC16).
		b := n.Bounds()
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				c := n.RGBA64At(b.Min.X+x, b.Min.Y+y)
				o := y*dst.Stride + x*4
				dst.Pix[o+0] = u16ToU8(c.R)
				dst.Pix[o+1] = u16ToU8(c.G)
				dst.Pix[o+2] = u16ToU8(c.B)
				dst.Pix[o+3] = u16ToU8(c.A)
			}
		}
		return dst
	case *image.Gray16:
		b := n.Bounds()
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				v := u16ToU8(n.Gray16At(b.Min.X+x, b.Min.Y+y).Y)
				o := y*dst.Stride + x*4
				dst.Pix[o+0] = v
				dst.Pix[o+1] = v
				dst.Pix[o+2] = v
				dst.Pix[o+3] = 255
			}
		}
		return dst
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			o := y*dst.Stride + x*4
			dst.Pix[o+0] = c.R
			dst.Pix[o+1] = c.G
			dst.Pix[o+2] = c.B
			dst.Pix[o+3] = c.A
		}
	}
	return dst
}

// rustPathExt mirrors std::path::Path::extension(): dotfiles with no second
// dot (e.g. ".svg", ".json") and trailing dots return "".
func rustPathExt(path string) string {
	base := filepath.Base(path)
	if base == "." || base == ".." {
		return ""
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot == len(base)-1 {
		return ""
	}
	return base[dot+1:]
}

// readSource mirrors src/icon.rs::read_source.
func readSource(path string) (Source, error) {
	ext := rustPathExt(path)
	if ext == "" {
		return nil, errors.New("Error loading image")
	}
	if ext == "svg" {
		return nil, fmt.Errorf("%s: %w", path, ErrSVGUnsupported)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read and decode source image %s: %w", path, err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("failed to read and decode source image %s: %w", path, err)
	}
	return RasterSource{Img: toNRGBA(img)}, nil
}

// fitToSquare mirrors src/icon.rs::fit_to_square.
func fitToSquare(src Source, fit Fit) Source {
	switch s := src.(type) {
	case SVGSource:
		s.Fit = fit
		return s
	case RasterSource:
		w, h := s.dimensions()
		switch fit {
		case FitCover:
			side := min(w, h)
			return RasterSource{Img: cropNRGBA(s.Img, (w-side)/2, (h-side)/2, side, side)}
		case FitContain:
			side := max(w, h)
			canvas := image.NewNRGBA(image.Rect(0, 0, side, side))
			overlay(canvas, s.Img, (side-w)/2, (side-h)/2)
			return RasterSource{Img: canvas}
		default:
			return s
		}
	default:
		return src
	}
}

// Run executes icon generation mirroring src/icon.rs::command.
// defaultOutDir is used when opts.Output is empty (typically <project>/icons).
func Run(opts Options, defaultOutDir string, logInfo func(action, msg string)) error {
	if logInfo == nil {
		logInfo = func(string, string) {}
	}
	outDir := opts.Output
	if outDir == "" {
		outDir = defaultOutDir
	}
	if outDir == "" {
		return errors.New("missing output directory")
	}
	for _, s := range opts.PNG {
		if s == 0 {
			return errors.New("PNG icon sizes must be greater than 0")
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("can't create output directory %s: %w", outDir, err)
	}

	var manifest *Manifest
	if rustPathExt(opts.Input) == "json" {
		m, err := parseManifest(opts.Input)
		if err != nil {
			return err
		}
		manifest = m
	}

	bgColorStr := opts.IOSColor
	if manifest != nil && manifest.BGColor != nil {
		bgColorStr = *manifest.BGColor
	}
	bgColor, err := parseBGColor(bgColorStr)
	if err != nil {
		return err
	}

	defaultIcon := opts.Input
	if manifest != nil {
		defaultIcon = filepath.Join(filepath.Dir(opts.Input), manifest.Default)
	}
	source, err := readSource(defaultIcon)
	if err != nil {
		return err
	}
	w, h := source.dimensions()
	if w != h {
		if opts.Fit != FitNone {
			logInfo("Fit", fmt.Sprintf("Squaring %dx%d source with `%s`", w, h, opts.Fit))
			source = fitToSquare(source, opts.Fit)
		} else {
			return errors.New("Source image must be square; pass `--fit cover` or `--fit contain` to convert a non-square source")
		}
	}

	if len(opts.PNG) == 0 {
		if err := appx(source, outDir, logInfo); err != nil {
			return fmt.Errorf("Failed to generate appx icons: %w", err)
		}
		if err := icns(source, outDir, logInfo); err != nil {
			return fmt.Errorf("Failed to generate .icns file: %w", err)
		}
		if err := ico(source, outDir, logInfo); err != nil {
			return fmt.Errorf("Failed to generate .ico file: %w", err)
		}
		if err := pngIcons(source, outDir, bgColor, logInfo); err != nil {
			return fmt.Errorf("Failed to generate png icons: %w", err)
		}
		if err := androidIcons(source, opts.Input, manifest, bgColor, outDir, logInfo); err != nil {
			return fmt.Errorf("Failed to generate android icons: %w", err)
		}
		return nil
	}

	for _, size := range opts.PNG {
		name := fmt.Sprintf("%dx%d.png", size, size)
		logInfo("PNG", "Creating "+name)
		if err := resizeAndSavePNG(source, int(size), filepath.Join(outDir, name), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func parseManifest(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read manifest file %s: %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("failed to parse manifest file %s: %w", path, err)
	}
	return &m, nil
}

type background struct {
	isImage bool
	col     color.NRGBA
	img     Source
}

func resizePNG(source Source, size int, bg *background, scalePercent *float32) (*image.NRGBA, error) {
	img, err := source.resizeExact(size)
	if err != nil {
		return nil, err
	}
	if bg == nil {
		return img, nil
	}
	var canvas *image.NRGBA
	if bg.isImage {
		canvas, err = bg.img.resizeExact(size)
		if err != nil {
			return nil, err
		}
	} else {
		canvas = fillNRGBA(size, size, bg.col)
	}
	fg := img
	if scalePercent != nil {
		fg = resizeAsset(img, size, *scalePercent)
	}
	overlay(canvas, fg, 0, 0)
	return canvas, nil
}

func resizeAndSavePNG(source Source, size int, outPath string, bg *background, scalePercent *float32) error {
	img, err := resizePNG(source, size, bg, scalePercent)
	if err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("failed to create output file %s: %w", outPath, err)
	}
	writeErr := writePNG(f, img)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("failed to write output file %s: %w", outPath, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("failed to save output file %s: %w", outPath, closeErr)
	}
	return nil
}

func appx(source Source, outDir string, logInfo func(string, string)) error {
	logInfo("Appx", "Creating StoreLogo.png")
	if err := resizeAndSavePNG(source, 50, filepath.Join(outDir, "StoreLogo.png"), nil, nil); err != nil {
		return err
	}
	for _, size := range []int{30, 44, 71, 89, 107, 142, 150, 284, 310} {
		name := fmt.Sprintf("Square%dx%dLogo.png", size, size)
		logInfo("Appx", "Creating "+name)
		if err := resizeAndSavePNG(source, size, filepath.Join(outDir, name), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

type icnsEntry struct {
	Size   int    `json:"size"`
	OSType string `json:"ostype"`
}

func icns(source Source, outDir string, logInfo func(string, string)) error {
	logInfo("ICNS", "Creating icon.icns")
	var entries map[string]icnsEntry
	if err := json.Unmarshal(icnsEntriesJSON, &entries); err != nil {
		return err
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var chunks []icnsChunk
	for _, k := range keys {
		entry := entries[k]
		img, err := source.resizeExact(entry.Size)
		if err != nil {
			return err
		}
		switch entry.OSType {
		case "is32":
			rgb, mask := encodeICNSRGBWithMask(img)
			chunks = append(chunks, icnsChunk{ostype: "is32", data: rgb}, icnsChunk{ostype: "s8mk", data: mask})
		case "il32":
			rgb, mask := encodeICNSRGBWithMask(img)
			chunks = append(chunks, icnsChunk{ostype: "il32", data: rgb}, icnsChunk{ostype: "l8mk", data: mask})
		default:
			data, err := encodePNGBytes(img)
			if err != nil {
				return err
			}
			chunks = append(chunks, icnsChunk{ostype: entry.OSType, data: data})
		}
	}
	icnsPath := filepath.Join(outDir, "icon.icns")
	f, err := os.Create(icnsPath)
	if err != nil {
		return fmt.Errorf("failed to create output file %s: %w", icnsPath, err)
	}
	writeErr := encodeICNS(f, chunks)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("failed to write output file %s: %w", icnsPath, writeErr)
	}
	return closeErr
}

func ico(source Source, outDir string, logInfo func(string, string)) error {
	logInfo("ICO", "Creating icon.ico")
	sizes := []int{16, 24, 32, 48, 64, 256}
	frames := make([]*image.NRGBA, 0, len(sizes))
	for _, size := range sizes {
		img, err := source.resizeExact(size)
		if err != nil {
			return err
		}
		frames = append(frames, img)
	}
	icoPath := filepath.Join(outDir, "icon.ico")
	f, err := os.Create(icoPath)
	if err != nil {
		return fmt.Errorf("failed to create output file %s: %w", icoPath, err)
	}
	writeErr := encodeICO(f, frames)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("failed to encode images: %w", writeErr)
	}
	return closeErr
}

type androidIconKind int

const (
	androidIconRegular androidIconKind = iota
	androidIconRounded
)

func androidIcons(source Source, inputPath string, manifest *Manifest, bgColor color.NRGBA, outDir string, logInfo func(string, string)) error {
	androidOut := filepath.Join(filepath.Dir(outDir), "gen", "android", "app", "src", "main", "res")
	out := filepath.Join(outDir, "android")
	if info, err := os.Stat(androidOut); err == nil && info.IsDir() {
		out = androidOut
	} else if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("can't create Android output directory %s: %w", out, err)
	}

	targets := []struct {
		name           string
		size           int
		foregroundSize int
	}{
		{"hdpi", 72, 162},
		{"mdpi", 48, 108},
		{"xhdpi", 96, 216},
		{"xxhdpi", 144, 324},
		{"xxxhdpi", 192, 432},
	}

	var fgSource Source
	var bgSource Source
	hasMonochrome := false
	var mcSource Source
	if manifest != nil {
		fgRel := manifest.Default
		if manifest.AndroidFG != nil {
			fgRel = *manifest.AndroidFG
		}
		var err error
		fgSource, err = readSource(filepath.Join(filepath.Dir(inputPath), fgRel))
		if err != nil {
			return err
		}
		if manifest.AndroidBG != nil {
			bgSource, err = readSource(filepath.Join(filepath.Dir(inputPath), *manifest.AndroidBG))
			if err != nil {
				return err
			}
		}
		if manifest.AndroidMonochrome != nil {
			hasMonochrome = true
			mcSource, err = readSource(filepath.Join(filepath.Dir(inputPath), *manifest.AndroidMonochrome))
			if err != nil {
				return err
			}
		}
	}

	for _, t := range targets {
		folderName := "mipmap-" + t.name
		folder := filepath.Join(out, folderName)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return fmt.Errorf("failed to create Android mipmap output directory %s: %w", folder, err)
		}
		fg := source
		if fgSource != nil {
			fg = fgSource
		}
		logInfo("Android", fmt.Sprintf("Creating %s/ic_launcher_foreground.png", folderName))
		if err := resizeAndSavePNG(fg, t.foregroundSize, filepath.Join(folder, "ic_launcher_foreground.png"), nil, nil); err != nil {
			return err
		}
		if bgSource != nil {
			logInfo("Android", fmt.Sprintf("Creating %s/ic_launcher_background.png", folderName))
			if err := resizeAndSavePNG(bgSource, t.foregroundSize, filepath.Join(folder, "ic_launcher_background.png"), nil, nil); err != nil {
				return err
			}
		}
		if hasMonochrome {
			logInfo("Android", fmt.Sprintf("Creating %s/ic_launcher_monochrome.png", folderName))
			if err := resizeAndSavePNG(mcSource, t.foregroundSize, filepath.Join(folder, "ic_launcher_monochrome.png"), nil, nil); err != nil {
				return err
			}
		}

		for _, item := range []struct {
			file string
			kind androidIconKind
		}{
			{"ic_launcher_round.png", androidIconRounded},
			{"ic_launcher.png", androidIconRegular},
		} {
			logInfo("Android", fmt.Sprintf("Creating %s/%s", folderName, item.file))
			var margin, radius int
			if item.kind == androidIconRegular {
				radius = int(math.Round(float64(float32(t.size) * 0.0833)))
				margin = radius
			} else {
				margin = int(math.Round(float64(float32(t.size) * 0.04)))
				radius = int(math.Round(float64(float32(t.size) * 0.5)))
			}
			var img *image.NRGBA
			var err error
			if bgSource != nil && fgSource != nil {
				var scale *float32
				if manifest != nil {
					scale = manifest.AndroidFGScale
				}
				img, err = resizePNG(fgSource, t.size, &background{isImage: true, img: bgSource}, scale)
			} else {
				img, err = resizePNG(source, t.size, nil, nil)
			}
			if err != nil {
				return err
			}
			masked := applyRoundMask(img, t.size, margin, radius)
			outPath := filepath.Join(folder, item.file)
			f, err := os.Create(outPath)
			if err != nil {
				return fmt.Errorf("failed to create output file %s: %w", outPath, err)
			}
			writeErr := writePNG(f, masked)
			closeErr := f.Close()
			if writeErr != nil {
				return fmt.Errorf("failed to write output file %s: %w", outPath, writeErr)
			}
			if closeErr != nil {
				return fmt.Errorf("failed to flush output file %s: %w", outPath, closeErr)
			}
		}
	}

	var launcher strings.Builder
	launcher.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<adaptive-icon xmlns:android=\"http://schemas.android.com/apk/res/android\">\n  <foreground android:drawable=\"@mipmap/ic_launcher_foreground\"/>")
	if bgSource != nil {
		launcher.WriteString("\n  <background android:drawable=\"@mipmap/ic_launcher_background\"/>")
	} else {
		valuesDir := filepath.Join(out, "values")
		if err := os.MkdirAll(valuesDir, 0o755); err != nil {
			return fmt.Errorf("can't create Android values output directory %s: %w", valuesDir, err)
		}
		xml := fmt.Sprintf("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<resources>\n  <color name=\"ic_launcher_background\">%s</color>\n</resources>", androidColor(bgColor))
		if err := os.WriteFile(filepath.Join(valuesDir, "ic_launcher_background.xml"), []byte(xml), 0o644); err != nil {
			return fmt.Errorf("failed to write Android color file: %w", err)
		}
		launcher.WriteString("\n  <background android:drawable=\"@color/ic_launcher_background\"/>")
	}
	if hasMonochrome {
		launcher.WriteString("\n  <monochrome android:drawable=\"@mipmap/ic_launcher_monochrome\"/>")
	}
	launcher.WriteString("\n</adaptive-icon>")

	anyDPI := filepath.Join(out, "mipmap-anydpi-v26")
	if err := os.MkdirAll(anyDPI, 0o755); err != nil {
		return fmt.Errorf("can't create Android mipmap-anydpi-v26 output directory %s: %w", anyDPI, err)
	}
	return os.WriteFile(filepath.Join(anyDPI, "ic_launcher.xml"), []byte(launcher.String()), 0o644)
}

func pngIcons(source Source, outDir string, iosColor color.NRGBA, logInfo func(string, string)) error {
	for _, size := range []int{32, 64, 128, 256, 512} {
		var name string
		switch size {
		case 256:
			name = "128x128@2x.png"
		case 512:
			name = "icon.png"
		default:
			name = fmt.Sprintf("%dx%d.png", size, size)
		}
		logInfo("PNG", "Creating "+name)
		if err := resizeAndSavePNG(source, size, filepath.Join(outDir, name), nil, nil); err != nil {
			return err
		}
	}

	iosOut := filepath.Join(filepath.Dir(outDir), "gen", "apple", "Assets.xcassets", "AppIcon.appiconset")
	out := filepath.Join(outDir, "ios")
	if info, err := os.Stat(iosOut); err == nil && info.IsDir() {
		out = iosOut
	} else if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("failed to create iOS output directory %s: %w", out, err)
	}

	targets := []struct {
		size        float32
		multipliers []int
		hasExtra    bool
	}{
		{20, []int{1, 2, 3}, true},
		{29, []int{1, 2, 3}, true},
		{40, []int{1, 2, 3}, true},
		{60, []int{2, 3}, false},
		{76, []int{1, 2}, false},
		{83.5, []int{2}, false},
		{512, []int{2}, false},
	}
	bg := &background{col: iosColor}
	for _, t := range targets {
		sizeStr := fmt.Sprintf("%gx%g", t.size, t.size)
		if t.size == 512 {
			sizeStr = "512"
		}
		if t.hasExtra {
			name := fmt.Sprintf("AppIcon-%s@2x-1.png", sizeStr)
			logInfo("iOS", "Creating "+name)
			if err := resizeAndSavePNG(source, int(t.size*2), filepath.Join(out, name), bg, nil); err != nil {
				return err
			}
		}
		for _, m := range t.multipliers {
			name := fmt.Sprintf("AppIcon-%s@%dx.png", sizeStr, m)
			logInfo("iOS", "Creating "+name)
			if err := resizeAndSavePNG(source, int(t.size*float32(m)), filepath.Join(out, name), bg, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

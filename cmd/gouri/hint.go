package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const starHintLine = "Tip: Enjoying Gouri? Star us on GitHub -> https://github.com/choism4/gouri"

func isInteractiveTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func isTruthyEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func shouldPrintStarHint(w io.Writer, jsonOut bool, getenv func(string) string, ttyCheck func(io.Writer) bool) bool {
	if jsonOut || w == nil {
		return false
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if isTruthyEnv(getenv("GOURI_NO_HINT")) || isTruthyEnv(getenv("CI")) {
		return false
	}
	if ttyCheck == nil {
		ttyCheck = isInteractiveTTY
	}
	return ttyCheck(w)
}

func maybePrintStarHint(w io.Writer, jsonOut bool) {
	if shouldPrintStarHint(w, jsonOut, os.Getenv, isInteractiveTTY) {
		fmt.Fprintln(w, starHintLine)
	}
}

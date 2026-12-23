//go:build ignore

// Check files skipped by ./..., including custom tags, tests and nested modules.
package main

import (
	"bytes"
	"fmt"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Could the expression have the requested value outside mobile? Treat every
// other tag as unknown, even when it occurs more than once.
func possible(x constraint.Expr, want bool) bool {
	switch e := x.(type) {
	case *constraint.TagExpr:
		return !want || (e.Tag != "ios" && e.Tag != "android")
	case *constraint.NotExpr:
		return possible(e.X, !want)
	case *constraint.AndExpr:
		if want {
			return possible(e.X, true) && possible(e.Y, true)
		}
		return possible(e.X, false) || possible(e.Y, false)
	case *constraint.OrExpr:
		if want {
			return possible(e.X, true) || possible(e.Y, true)
		}
		return possible(e.X, false) && possible(e.Y, false)
	}
	panic("unknown constraint")
}

func mobileTag(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	for _, raw := range bytes.Split(data, []byte("\n")) {
		line := strings.TrimSpace(string(raw))
		if line != "" && !strings.HasPrefix(line, "//") {
			break
		}
		if constraint.IsGoBuild(line) {
			e, err := constraint.Parse(line)
			return err == nil && !possible(e, true)
		}
	}
	return false
}

func main() {
	files, err := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		panic(err)
	}
	targets, err := exec.Command("go", "tool", "dist", "list").Output()
	if err != nil {
		panic(err)
	}
	mobile := map[string]bool{"android": true, "ios": true}
	for _, target := range strings.Fields(string(targets)) {
		if os, arch, ok := strings.Cut(target, "/"); ok && mobile[os] {
			mobile[os+"_"+arch] = true
		}
	}
	paths := strings.Split(string(files), "\x00")
	// Go selects native files only in a Go package directory. Include tests
	// and every build tag, even in otherwise hidden directories.
	goDirs := make(map[string]bool)
	for _, path := range paths {
		if filepath.Ext(path) == ".go" {
			goDirs[filepath.Dir(path)] = true
		}
	}
	failed := false
	for _, path := range paths {
		ext := filepath.Ext(path)
		base := strings.TrimSuffix(filepath.Base(path), ext)
		if ext == ".go" {
			data, err := os.ReadFile(path)
			if err != nil {
				panic(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				panic(err)
			}
			cgo := false
			for _, group := range f.Comments {
				for _, line := range strings.Split(group.Text(), "\n") {
					fields := strings.Fields(line)
					if len(fields) > 0 && fields[0] == "#cgo" {
						cgo = true
					}
				}
			}
			for _, imp := range f.Imports {
				name, _ := strconv.Unquote(imp.Path.Value)
				if name == "C" {
					cgo = true
				}
			}
			if !cgo || mobileTag(data) {
				continue
			}
			base = strings.TrimSuffix(base, "_test")
		} else {
			if !goDirs[filepath.Dir(path)] {
				continue
			}
			switch strings.ToLower(ext) {
			case ".c", ".cc", ".cpp", ".cxx", ".m", ".mm", ".s", ".sx", ".syso", ".f", ".for", ".f90", ".swig", ".swigcxx":
			default:
				continue
			}
		}
		allowed := false
		for suffix := range mobile {
			if strings.HasSuffix(base, "_"+suffix) {
				allowed = true
				break
			}
		}
		if !allowed {
			fmt.Fprintln(os.Stderr, "forbidden native source", path)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

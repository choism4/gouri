// SPDX-License-Identifier: MIT
package rustpath

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func opt(v string, ok bool) string {
	if !ok {
		return "-"
	}
	return "+" + v
}
func formatParts(next func() (Component, bool)) string {
	var v []string
	for {
		c, ok := next()
		if !ok {
			break
		}
		k := fmt.Sprint(c.Kind)
		if c.Kind == PrefixComponent {
			k += fmt.Sprint(c.Prefix.Kind)
		}
		v = append(v, k+c.Text)
	}
	return strings.Join(v, "|")
}
func record(s System, p, q, ext string, absolute bool, ctx Context) string {
	a, b := s.Components(p), s.Components(p)
	pop, file, ex := p, p, p
	popped := s.Pop(&pop)
	s.SetFileName(&file, q)
	changed := s.SetExtension(&ex, ext)
	h := fnv.New64a()
	s.Hash(p, h)
	abs := ""
	if absolute {
		x, e := s.Absolute(p, ctx)
		abs = opt(x, e == nil)
	}
	return strings.Join([]string{formatParts(a.Next), formatParts(b.NextBack), fmt.Sprint(s.HasRoot(p)), fmt.Sprint(s.IsAbsolute(p)), s.Join(p, q), fmt.Sprint(popped), pop, file, fmt.Sprint(changed), ex, opt(s.FileName(p)), opt(s.FileStem(p)), opt(s.Extension(p)), opt(s.StripPrefix(p, q)), fmt.Sprint(s.StartsWith(p, q)), fmt.Sprint(s.EndsWith(p, q)), opt(s.Parent(p)), strings.Join(s.Ancestors(p), "|"), fmt.Sprint(s.Equal(p, q)), fmt.Sprint(h.Sum64()), s.Simplified(p), abs}, "\t")
}
func TestNative(t *testing.T) {
	bin := os.Getenv("RUSTPATH_ORACLE")
	if bin == "" {
		t.Skip("set RUSTPATH_ORACLE to the native recorder")
	}
	s := Unix
	if runtime.GOOS == "windows" {
		s = Windows
	}
	cwd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	if s == Unix {
		cwd, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := Context{Current: cwd}
	r := rand.New(rand.NewSource(187205))
	roots := []string{"", "/", "//", "///", "./", "../", `C:`, `c:\`, `C:.\`, `\\server\share`, `\\?\UNC\server\share\`, `\\.\COM1\`, `\\?\c:\`, `\\?\Volume\`, `//srv/share/`, `\\?\`, `\`}
	names := []string{"", "x", ".", "..", "...", "a.b.c", "한글", "🦀", "con", "NUL.txt", "A  ", ".ext", "x.", "file..  ", "a b", "a", "b"}
	pick := func(v []string) string { return v[r.Intn(len(v))] }
	makePath := func() string {
		v := pick(roots)
		n := r.Intn(8)
		for j := 0; j < n; j++ {
			if j > 0 {
				v += pick([]string{"/", "//", `\`, `\\`})
			}
			v += pick(names)
		}
		return v
	}
	var input bytes.Buffer
	var want []string
	add := func(p, q, ext string, absolute bool) {
		flag := 0
		if absolute {
			flag = 1
		}
		fmt.Fprintf(&input, "%s\t%s\t%s\t%d\n", p, q, ext, flag)
		want = append(want, record(s, p, q, ext, absolute, ctx))
	}
	for i := 0; i < 30000; i++ {
		p, q := makePath(), makePath()
		switch i % 5 {
		case 0:
			q = p
		case 1:
			q = pick(roots)
		case 2:
			q = pick(names)
		}
		add(p, q, pick([]string{"", "rs", "a.b", "한글"}), s == Unix || s.Prefix(p).IsVerbatim())
	}
	for i := 0; i < 2000; i++ {
		p := "base"
		for j := 0; j < 6; j++ {
			p += "/" + pick([]string{"dir", ".", "..", "b", "x.z", "한글"})
		}
		add(p+"/file", "base", "go", true)
	}
	cmd := exec.Command(bin)
	cmd.Stdin = &input
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatal(len(got), len(want))
	}
	lines := strings.Split(input.String(), "\n")
	n := 0
	for i, line := range got {
		if line != want[i] {
			for j, x := range strings.Split(line, "\t") {
				if y := strings.Split(want[i], "\t")[j]; x != y {
					if n < 10 {
						t.Errorf("%q field %d Rust %q Go %q", lines[i], j, x, y)
					}
					n++
				}
			}
		}
	}
	t.Logf("%d inputs, %d field differences", len(got), n)
}

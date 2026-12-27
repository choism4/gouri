package migrate

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

const cliPackage = "@tauri-apps/cli"

// The JS CLI chooses the bundler independently of the Rust app's Cargo.lock.
// Read project files only, never execute the CLI or infer an installed version
// from a range such as ^2.10.1.
func (c translateContext) cliVersion() string {
	dir := c.frontendDir
	if dir == "" {
		dir = c.projectRoot
	}
	rel, err := filepath.Rel(c.projectRoot, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	root, err := os.OpenRoot(c.projectRoot)
	if err != nil {
		return ""
	}
	defer root.Close()
	frontend, err := root.OpenRoot(rel)
	if err != nil {
		return ""
	}
	defer frontend.Close()
	version := func(s string) string {
		v, err := tauriutils.ParseSemver(s)
		if err != nil || !strings.HasPrefix(v, "2.") {
			return ""
		}
		return v
	}
	var installed struct{ Name, Version string }
	if readPackageJSON(frontend, "node_modules/"+cliPackage+"/package.json", &installed) && installed.Name == cliPackage {
		if v := version(installed.Version); v != "" {
			return v
		}
	}
	// A pnpm workspace can link to a store above the selected project.
	// Read the local link's package identifier, never its external target.
	if link, err := frontend.Readlink("node_modules/" + cliPackage); err == nil {
		const prefix = "/.pnpm/@tauri-apps+cli@"
		if _, tail, ok := strings.Cut(filepath.ToSlash(link), prefix); ok {
			if v, ok := strings.CutSuffix(tail, "/node_modules/"+cliPackage); ok && version(v) != "" {
				return version(v)
			}
		}
	}
	var pkg struct{ DevDependencies, Dependencies map[string]string }
	if !readPackageJSON(frontend, "package.json", &pkg) {
		return ""
	}
	declared := pkg.DevDependencies[cliPackage]
	if declared == "" {
		declared = pkg.Dependencies[cliPackage]
	}
	if declared == "" {
		return ""
	}
	if v := version(declared); v != "" {
		return v
	}
	var lock struct {
		Packages, Dependencies map[string]struct{ Version string }
	}
	if readPackageJSON(frontend, "package-lock.json", &lock) {
		if v := version(lock.Packages["node_modules/"+cliPackage].Version); v != "" {
			return v
		}
		if v := version(lock.Dependencies[cliPackage].Version); v != "" {
			return v
		}
	}
	f, err := frontend.Open("pnpm-lock.yaml")
	if err != nil {
		return ""
	}
	defer f.Close()
	// Only accept an unambiguous locked package. Two versions may belong
	// to separate applications in a monorepo.
	scan := bufio.NewScanner(f)
	var found string
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if !strings.HasSuffix(line, ":") {
			continue
		}
		spec := strings.Trim(strings.TrimSuffix(line, ":"), "'\"")
		spec = strings.TrimPrefix(spec, "/")
		if tail, ok := strings.CutPrefix(spec, cliPackage+"@"); ok {
			v := version(tail)
			if v == "" || found != "" && v != found {
				return ""
			}
			found = v
		}
	}
	if scan.Err() != nil {
		return ""
	}
	return found
}

func readPackageJSON(root *os.Root, path string, out any) bool {
	f, err := root.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 32<<20 {
		return false
	}
	dec := json.NewDecoder(io.LimitReader(f, 32<<20))
	return dec.Decode(out) == nil && dec.Decode(new(any)) == io.EOF
}

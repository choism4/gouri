package jsbundle

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The bundler's matchers replace these expressions so that apps do not link
// regexp; the test keeps them as the specification. reExportDef's capture
// starts with \S: the earlier `(.+?)` also accepted "export default" followed
// only by spaces, by backtracking into them, and bundled `const __default = ;`.
var (
	reImportNamed = regexp.MustCompile(`^import\s*\{([^}]*)\}\s*from\s*'\./([A-Za-z0-9_.-]+\.js)';\s*$`)
	reImportStar  = regexp.MustCompile(`^import\s*\*\s*as\s+([A-Za-z_$][\w$]*)\s+from\s*'\./([A-Za-z0-9_.-]+\.js)';\s*$`)
	reExportDecl  = regexp.MustCompile(`^export\s+((?:async\s+)?function\*?|class|const|let)\s+([A-Za-z_$][\w$]*)`)
	reExportFrom  = regexp.MustCompile(`^\}\s*from\s*'\./([A-Za-z0-9_.-]+\.js)';\s*$`)
	reExportDef   = regexp.MustCompile(`^export\s+default\s+(\S.*?);?\s*$`)
	reIdent       = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
)

var matcherCases = []string{
	`import { a, b as c } from './x.js';`,
	`import{a}from'./x.js';`,
	"import {\ta } from './x-y_z.1.js';\r",
	`import { a } from './x.js'; // trailing`,
	`import { a } from './.js';`,
	`import { a } from './x.mjs';`,
	`import { a } from "./x.js";`,
	`import { a } from './x.js'`,
	`import * as ns from './x.js';`,
	`import*as ns from'./x.js';`,
	`import * asns from './x.js';`,
	`import * as nsfrom './x.js';`,
	`import * as 1ns from './x.js';`,
	`import * as $n_1 from './x.js';  `,
	`import x from './x.js';`,
	`export function f() {`,
	`export async function f() {`,
	`export async  function* g() {`,
	`export function* g() {`,
	`export function*g() {`,
	`export asyncfunction f() {`,
	`export class C {`,
	`export const x = 1;`,
	`export constant x = 1;`,
	`export let $y;`,
	`export var z;`,
	`export  const _a1=2`,
	`export default x;`,
	`export default x ;`,
	`export default foo(1);   `,
	`export default ;`,
	`export default;`,
	`export defaultx;`,
	`export default function () {}`,
	`} from './x.js';`,
	`}from'./x.js';  `,
	`} from './x.js'`,
	`};`,
	`a`, `$`, `_1`, `1a`, `a-b`, `a b`, ``,
}

func TestMatchersAgreeWithTheirExpressions(t *testing.T) {
	lines := append([]string(nil), matcherCases...)
	// Every line of the real modules as well.
	files, _ := filepath.Glob(filepath.Join("..", "..", "js", "@gouri-apps", "tauri-compat", "*.js"))
	if len(files) == 0 {
		t.Fatal("no compat modules found")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(string(raw), "\n") {
			lines = append(lines, strings.TrimRight(l, " \t"))
		}
	}
	for _, l := range lines {
		g := reImportNamed.FindStringSubmatch(l)
		list, dep, ok := matchImportNamed(l)
		if (g != nil) != ok || ok && (g[1] != list || g[2] != dep) {
			t.Errorf("matchImportNamed(%q) = %q, %q, %v; expression %q", l, list, dep, ok, g)
		}
		g = reImportStar.FindStringSubmatch(l)
		local, dep, ok := matchImportStar(l)
		if (g != nil) != ok || ok && (g[1] != local || g[2] != dep) {
			t.Errorf("matchImportStar(%q) = %q, %q, %v; expression %q", l, local, dep, ok, g)
		}
		g = reExportDecl.FindStringSubmatch(l)
		name, ok := matchExportDecl(l)
		if (g != nil) != ok || ok && g[2] != name {
			t.Errorf("matchExportDecl(%q) = %q, %v; expression %q", l, name, ok, g)
		}
		g = reExportDef.FindStringSubmatch(l)
		expr, ok := matchExportDefault(l)
		if (g != nil) != ok || ok && g[1] != expr {
			t.Errorf("matchExportDefault(%q) = %q, %v; expression %q", l, expr, ok, g)
		}
		g = reExportFrom.FindStringSubmatch(l)
		dep, ok = matchExportFrom(l)
		if (g != nil) != ok || ok && g[1] != dep {
			t.Errorf("matchExportFrom(%q) = %q, %v; expression %q", l, dep, ok, g)
		}
		if reIdent.MatchString(l) != isIdent(l) {
			t.Errorf("isIdent(%q) = %v", l, isIdent(l))
		}
	}
}

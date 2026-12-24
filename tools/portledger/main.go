// Command portledger keeps the port ledger: one row for every function,
// method, trait impl and event-handler branch of the pinned upstream crates
// (port/upstream.json), with the Go code that covers it and a review status.
//
//	portledger update   add new upstream entries, refresh lines, keep reviews
//	portledger check             fail on absent, stale or dangling rows (CI)
//	portledger check-regressions fail if checked rows regress vs -base commit
//	portledger mark     apply review rows from stdin
//	portledger summary  rewrite port/SUMMARY.md
//	portledger list     print the upstream entries as the scanner sees them
//	portledger export   print all rows with Go references resolved to file:line
//
// See port/README.md for the row format and the meaning of each status.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

const modulePath = "github.com/choism4/gouri"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "portledger:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: portledger update|check|check-regressions|mark|summary|list|export [flags]")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	cache := fs.String("cache", defaultCache(), "directory for the downloaded upstream crates")
	offline := fs.Bool("offline", false, "check: only validate the rows and their Go references, without the upstream sources")
	profile := fs.String("coverprofile", "", "check: also require that the tests in this go test profile run the code of every row with unit evidence")
	baseRev := fs.String("base", "", "check-regressions: base commit to compare against")
	targetRev := fs.String("target", "", "check-regressions: target commit (defaults to working tree)")
	noMergeBase := fs.Bool("no-merge-base", false, "check-regressions: compare directly against -base instead of git merge-base")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if args[0] == "check-regressions" {
		problems, err := checkRegressions(*root, *baseRev, *targetRev, !*noMergeBase)
		if err != nil {
			return err
		}
		for i, p := range problems {
			if i == 50 {
				fmt.Fprintf(os.Stderr, "... and %d more\n", len(problems)-i)
				break
			}
			fmt.Fprintln(os.Stderr, "FAIL", p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d regression(s); see port/README.md", len(problems))
		}
		fmt.Println("PASS: no ledger regressions")
		return nil
	}
	l, err := openLedger(*root)
	if err != nil {
		return err
	}
	switch args[0] {
	case "update":
		up, err := l.upstream(*cache)
		if err != nil {
			return err
		}
		return l.update(up)
	case "check":
		problems := l.checkRows()
		if !*offline {
			up, err := l.upstream(*cache)
			if err != nil {
				return err
			}
			problems = append(l.checkUpstream(up), problems...)
		}
		if *profile != "" {
			f, err := os.Open(*profile)
			if err != nil {
				return err
			}
			defer f.Close()
			c, err := readCoverage(f, modulePath)
			if err != nil {
				return err
			}
			problems = append(problems, l.checkCoverage(c)...)
		}
		for i, p := range problems {
			if i == 50 {
				fmt.Fprintf(os.Stderr, "... and %d more\n", len(problems)-i)
				break
			}
			fmt.Fprintln(os.Stderr, "FAIL", p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d problem(s); see port/README.md", len(problems))
		}
		fmt.Printf("PASS: port ledger covers %d upstream entries\n", l.count())
		return nil
	case "mark":
		return l.mark(os.Stdin)
	case "summary":
		return os.WriteFile(filepath.Join(*root, "port", "SUMMARY.md"), []byte(l.summary()), 0o644)
	case "list":
		up, err := l.upstream(*cache)
		if err != nil {
			return err
		}
		for _, e := range flatten(up) {
			fmt.Printf("%s:%d\t%s\t%s\t%s\t%s\n", e.File, e.Line, e.OS, e.Kind, e.ID, e.Hash)
		}
		return nil
	case "export":
		return l.export(os.Stdout)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

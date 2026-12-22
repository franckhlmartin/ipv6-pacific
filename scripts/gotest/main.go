// Command gotest runs `go test -json` and prints a suite-wide summary:
// tests run / passed / skipped / failed (Go's own -v output is per-package only).
//
// Verbosity:
//
//	(default)  quiet — summary, plus FAIL/SKIP lines
//	-v         compact — one line per package: internal/httpserver  ....F.S
//	-vv        full — same as go test -v (every RUN/PASS plus test logs)
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const modulePath = "github.com/pacific-monitor/pacific-monitor/"

// testEvent is a subset of `go test -json` objects.
type testEvent struct {
	Time    time.Time `json:"Time"`
	Action  string    `json:"Action"`
	Package string    `json:"Package"`
	Test    string    `json:"Test"`
	Elapsed float64   `json:"Elapsed"`
	Output  string    `json:"Output"`
}

type counts struct {
	pass, fail, skip int
}

type verbosity int

const (
	verbQuiet verbosity = iota
	verbCompact
	verbFull
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	verb, rest := parseVerbosity(args)
	if !hasPackageArg(rest) {
		rest = append([]string{"./..."}, rest...)
	}

	goArgs := []string{"test", "-json"}
	if verb == verbFull {
		goArgs = append(goArgs, "-v")
	}
	goArgs = append(goArgs, rest...)
	cmd := exec.Command("go", goArgs...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gotest: %v\n", err)
		return 1
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "gotest: %v\n", err)
		return 1
	}

	tests, pkgs, noTests := consume(stdout, verb, os.Stdout)
	waitErr := cmd.Wait()

	printSummary(os.Stdout, tests, pkgs, noTests)
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "gotest: %v\n", waitErr)
		return 1
	}
	if tests.fail > 0 || pkgs.fail > 0 {
		return 1
	}
	return 0
}

// parseVerbosity strips -v / -vv / -verbose from args.
// -v and -v -v are equivalent to -vv (full). A single -v is compact progress.
func parseVerbosity(args []string) (verbosity, []string) {
	vCount := 0
	full := false
	var rest []string
	for _, a := range args {
		switch a {
		case "-vv":
			full = true
		case "-v", "-verbose":
			vCount++
		default:
			rest = append(rest, a)
		}
	}
	if full || vCount >= 2 {
		return verbFull, rest
	}
	if vCount == 1 {
		return verbCompact, rest
	}
	return verbQuiet, rest
}

func hasPackageArg(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		return true
	}
	return false
}

func shortPkg(pkg string) string {
	return strings.TrimPrefix(pkg, modulePath)
}

func isTopLevelTest(name string) bool {
	return name != "" && !strings.Contains(name, "/")
}

type pkgProgress struct {
	marks   []byte
	elapsed float64
	action  string
}

func consume(r io.Reader, verb verbosity, w io.Writer) (tests, pkgs counts, noTestN int) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	testState := map[string]string{}
	pkgState := map[string]string{}
	noTestPkgs := map[string]bool{}
	progress := map[string]*pkgProgress{}
	outBuf := map[string]*strings.Builder{}
	var failed, skipped []string

	flushPkg := func(pkg string) {
		if verb != verbCompact {
			return
		}
		p := progress[pkg]
		if p == nil {
			return
		}
		marks := string(p.marks)
		if marks == "" {
			marks = "-"
		}
		fmt.Fprintf(w, "%s: %s  %.2fs\n", shortPkg(pkg), marks, p.elapsed)
	}

	for sc.Scan() {
		line := sc.Bytes()
		var ev testEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			fmt.Fprintln(w, string(line))
			continue
		}
		if verb == verbFull && ev.Output != "" {
			fmt.Fprint(w, ev.Output)
		}
		if ev.Test != "" && ev.Output != "" && verb != verbFull {
			b := outBuf[ev.Package+"\t"+ev.Test]
			if b == nil {
				b = &strings.Builder{}
				outBuf[ev.Package+"\t"+ev.Test] = b
			}
			b.WriteString(ev.Output)
		}
		if ev.Test == "" && strings.Contains(ev.Output, "[no test files]") {
			noTestPkgs[ev.Package] = true
		}
		key := ev.Package + "\t" + ev.Test
		switch ev.Action {
		case "pass", "fail", "skip":
			if ev.Test == "" {
				if noTestPkgs[ev.Package] && ev.Action == "skip" {
					continue
				}
				pkgState[ev.Package] = ev.Action
				if progress[ev.Package] == nil {
					progress[ev.Package] = &pkgProgress{}
				}
				progress[ev.Package].elapsed = ev.Elapsed
				progress[ev.Package].action = ev.Action
				flushPkg(ev.Package)
				continue
			}
			testState[key] = ev.Action
			if isTopLevelTest(ev.Test) {
				p := progress[ev.Package]
				if p == nil {
					p = &pkgProgress{}
					progress[ev.Package] = p
				}
				switch ev.Action {
				case "pass":
					p.marks = append(p.marks, '.')
				case "fail":
					p.marks = append(p.marks, 'F')
				case "skip":
					p.marks = append(p.marks, 'S')
				}
			}
			label := shortPkg(ev.Package) + " " + ev.Test
			if ev.Action == "fail" {
				failed = append(failed, label)
			}
			if ev.Action == "skip" && isTopLevelTest(ev.Test) {
				skipped = append(skipped, label)
			}
			if verb == verbQuiet && ev.Action != "pass" {
				fmt.Fprintf(w, "--- %s: %s %s (%.2fs)\n", strings.ToUpper(ev.Action), ev.Package, ev.Test, ev.Elapsed)
			}
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "gotest: read: %v\n", err)
	}
	tests = tally(testState)
	pkgs = tally(pkgState)
	noTestN = len(noTestPkgs)

	if verb != verbFull && len(failed) > 0 {
		sort.Strings(failed)
		fmt.Fprintln(w, "\nFailed tests:")
		for _, n := range failed {
			fmt.Fprintln(w, "  ", n)
			if b := outBuf[failedKey(n)]; b != nil {
				fmt.Fprint(w, indentOutput(b.String()))
			}
		}
	}
	if verb == verbCompact && len(skipped) > 0 {
		sort.Strings(skipped)
		fmt.Fprintln(w, "\nSkipped tests:")
		for _, n := range skipped {
			fmt.Fprintln(w, "  ", n)
		}
	}
	return tests, pkgs, noTestN
}

func failedKey(label string) string {
	// label is "shortPkg TestName"; restore map key "fullPkg\tTest".
	i := strings.LastIndex(label, " ")
	if i < 0 {
		return label
	}
	pkg := label[:i]
	test := label[i+1:]
	if !strings.HasPrefix(pkg, "github.com/") {
		pkg = modulePath + pkg
	}
	return pkg + "\t" + test
}

func indentOutput(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		lines[i] = "    " + ln
	}
	return strings.Join(lines, "\n") + "\n"
}

func tally(state map[string]string) counts {
	var c counts
	for _, a := range state {
		switch a {
		case "pass":
			c.pass++
		case "fail":
			c.fail++
		case "skip":
			c.skip++
		}
	}
	return c
}

func printSummary(w io.Writer, tests, pkgs counts, noTestPkgs int) {
	run := tests.pass + tests.fail + tests.skip
	fmt.Fprintln(w)
	fmt.Fprintln(w, "=== Summary ===")
	fmt.Fprintf(w, "  packages: %d passed, %d failed, %d skipped\n", pkgs.pass, pkgs.fail, pkgs.skip)
	if noTestPkgs > 0 {
		fmt.Fprintf(w, "  packages with no tests: %d\n", noTestPkgs)
	}
	fmt.Fprintf(w, "  tests:    %d run, %d passed, %d skipped, %d failed\n", run, tests.pass, tests.skip, tests.fail)
}

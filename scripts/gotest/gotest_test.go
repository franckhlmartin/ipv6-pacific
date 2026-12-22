package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseVerbosity(t *testing.T) {
	cases := []struct {
		args []string
		want verbosity
		rest []string
	}{
		{nil, verbQuiet, nil},
		{[]string{"./internal/httpserver/..."}, verbQuiet, []string{"./internal/httpserver/..."}},
		{[]string{"-v"}, verbCompact, nil},
		{[]string{"-verbose", "./..."}, verbCompact, []string{"./..."}},
		{[]string{"-vv"}, verbFull, nil},
		{[]string{"-v", "-v"}, verbFull, nil},
		{[]string{"./internal/httpserver", "-v", "-count=1"}, verbCompact, []string{"./internal/httpserver", "-count=1"}},
		{[]string{"-v", "-vv"}, verbFull, nil},
	}
	for _, tc := range cases {
		got, rest := parseVerbosity(tc.args)
		if got != tc.want {
			t.Errorf("parseVerbosity(%q) verb=%d want %d", tc.args, got, tc.want)
		}
		if strings.Join(rest, " ") != strings.Join(tc.rest, " ") {
			t.Errorf("parseVerbosity(%q) rest=%q want %q", tc.args, rest, tc.rest)
		}
	}
}

func TestShortPkg(t *testing.T) {
	got := shortPkg("github.com/pacific-monitor/pacific-monitor/internal/httpserver")
	if got != "internal/httpserver" {
		t.Fatalf("got %q", got)
	}
}

func TestConsumeCompact(t *testing.T) {
	jsonLines := strings.Join([]string{
		`{"Action":"pass","Package":"github.com/pacific-monitor/pacific-monitor/internal/httpserver","Test":"TestA","Elapsed":0.01}`,
		`{"Action":"skip","Package":"github.com/pacific-monitor/pacific-monitor/internal/httpserver","Test":"TestB","Elapsed":0}`,
		`{"Action":"fail","Package":"github.com/pacific-monitor/pacific-monitor/internal/httpserver","Test":"TestC","Elapsed":0.2}`,
		`{"Action":"pass","Package":"github.com/pacific-monitor/pacific-monitor/internal/httpserver","Test":"TestA/sub","Elapsed":0}`,
		`{"Action":"pass","Package":"github.com/pacific-monitor/pacific-monitor/internal/httpserver","Elapsed":1.5}`,
	}, "\n") + "\n"
	var buf bytes.Buffer
	tests, pkgs, _ := consume(strings.NewReader(jsonLines), verbCompact, &buf)
	out := buf.String()
	if !strings.Contains(out, "internal/httpserver: .SF  1.50s") {
		t.Fatalf("compact line missing, got:\n%s", out)
	}
	if tests.pass != 2 || tests.skip != 1 || tests.fail != 1 {
		t.Fatalf("tests tally pass=%d skip=%d fail=%d", tests.pass, tests.skip, tests.fail)
	}
	if pkgs.pass != 1 {
		t.Fatalf("pkgs.pass=%d", pkgs.pass)
	}
	if !strings.Contains(out, "Skipped tests:") || !strings.Contains(out, "internal/httpserver TestB") {
		t.Fatalf("skip list missing:\n%s", out)
	}
	if !strings.Contains(out, "Failed tests:") || !strings.Contains(out, "internal/httpserver TestC") {
		t.Fatalf("fail list missing:\n%s", out)
	}
}

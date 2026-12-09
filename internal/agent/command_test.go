package agent

import (
	"slices"
	"testing"
)

func TestSimpleCommand(t *testing.T) {
	ok := map[string][]string{
		"go test ./...":                      {"go", "test", "./..."},
		"go test -run=TestX -count=1 ./a/b":  {"go", "test", "-run=TestX", "-count=1", "./a/b"},
		`coop work add "don't lose this"`:    {"coop", "work", "add", "don't lose this"},
		`coop work add 'costs $5; (really)'`: {"coop", "work", "add", "costs $5; (really)"},
		`go test -run 'Test[AB]'`:            {"go", "test", "-run", "Test[AB]"},
		"  go   vet  ":                       {"go", "vet"},
	}
	for in, want := range ok {
		if got, good := SimpleCommand(in); !good || !slices.Equal(got, want) {
			t.Errorf("%q = %q, %v", in, got, good)
		}
	}
	for _, in := range []string{
		"", "   ", "go test; rm -rf x", "go test && rm x", "go test || rm x", "go test & rm x",
		"go test | tee x", "go test > x", "go test < x", "go test 2>&1", "go test $(rm x)",
		"go test `rm x`", "go test $X", "go test ${X}", `go test "$X"`, `go test "$(rm x)"`,
		"go test \"`rm x`\"", `go test "a\"b"`, `go test a\ b`, "go test\nrm x", "go test 'a\nb'",
		"go\ttest", "go test *.go", "go test a?", "go test [ab]", "go test {a,b}", "go test ~/x",
		"go test !x", "go test #x", "go test (x)", "X=1 go test", "/usr/bin/go test", "./go test",
		`"go" test`, "'go' test", "go test 'x", `go test "x`, "go test\x00x", "gо test", // Cyrillic o
	} {
		if got, good := SimpleCommand(in); good {
			t.Errorf("%q must not be simple, got %q", in, got)
		}
	}
}

func TestGranted(t *testing.T) {
	grants := []string{"go test", "gofmt", "coop work add"}
	for _, c := range []string{"go test ./...", "gofmt -l .", "coop work add x"} {
		w, _ := SimpleCommand(c)
		if !Granted(w, grants) {
			t.Errorf("%q should be granted", c)
		}
	}
	for _, c := range []string{"go install x", "go", "gofmtx", "coop work done x", "coop work"} {
		w, _ := SimpleCommand(c)
		if Granted(w, grants) {
			t.Errorf("%q must not be granted", c)
		}
	}
}

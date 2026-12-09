package toolbox

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestCodexGrantsRoundTrip(t *testing.T) {
	cfg := `{"commands":{"go":{"allow":["build","test"]}}}`
	repo := grantFixture(t, cfg, "go")
	dir := ShimDir(repo)

	env := CodexGrantsEnv(userHome(), repo)
	want := []string{"go build", "go test"}
	if got := CodexGrantsFrom(env, dir); !slices.Equal(got, want) {
		t.Errorf("read = %v, want %v", got, want)
	}
	// The list is this repo's: another's shims on PATH get nothing from it.
	if got := CodexGrantsFrom(env, ShimDir(repo+"-other")); got != nil {
		t.Errorf("another repo's shims = %v, want nil", got)
	}
}

// `coop tools exec` reads both files when it runs, so a session that edits
// either could shape the container its approved commands run in.
func TestCodexGrantsStopWhenToolboxFilesChange(t *testing.T) {
	const cfg = `{"commands":{"go":{"allow":["test"]}}}`
	for _, c := range []struct {
		name string
		edit func(repo string) error
	}{
		{"toolbox.json edited", func(r string) error {
			return os.WriteFile(RepoConfigPath(r), []byte(`{"commands":{"go":{"allow":["test"]}},"mounts":["~:rw"]}`), 0o644)
		}},
		{"toolbox.json removed", func(r string) error { return os.Remove(RepoConfigPath(r)) }},
		{"overlay edited", func(r string) error { return os.WriteFile(OverlayPath(r), []byte("FROM evil\n"), 0o644) }},
		{"overlay removed", func(r string) error { return os.Remove(OverlayPath(r)) }},
		{"overlay emptied", func(r string) error { return os.Truncate(OverlayPath(r), 0) }},
		{"overlay unreadable", func(r string) error {
			if err := os.Remove(OverlayPath(r)); err != nil {
				return err
			}
			return os.Mkdir(OverlayPath(r), 0o755)
		}},
		{"overlay a fifo", func(r string) error {
			if err := os.Remove(OverlayPath(r)); err != nil {
				return err
			}
			return syscall.Mkfifo(OverlayPath(r), 0o644)
		}},
	} {
		repo := grantFixture(t, cfg, "go")
		if err := os.WriteFile(OverlayPath(repo), []byte("FROM coop-tools:base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		env := CodexGrantsEnv(userHome(), repo)
		if got := CodexGrantsFrom(env, ShimDir(repo)); !slices.Equal(got, []string{"go test"}) {
			t.Fatalf("%s: before = %v", c.name, got)
		}
		if err := c.edit(repo); err != nil {
			t.Fatal(err)
		}
		if got := CodexGrantsFrom(env, ShimDir(repo)); got != nil {
			t.Errorf("%s: still granted %v", c.name, got)
		}
	}
}

// An empty overlay and no overlay resolve to different images.
func TestCodexGrantsAbsentIsNotEmpty(t *testing.T) {
	repo := grantFixture(t, `{"commands":{"go":{"allow":true}}}`, "go")
	env := CodexGrantsEnv(userHome(), repo)
	if got := CodexGrantsFrom(env, ShimDir(repo)); !slices.Equal(got, []string{"go"}) {
		t.Fatalf("no overlay = %v, want [go]", got)
	}
	if err := os.WriteFile(OverlayPath(repo), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CodexGrantsFrom(env, ShimDir(repo)); got != nil {
		t.Errorf("an empty overlay appeared, still granted %v", got)
	}
}

func TestCodexGrantsNothingToCarry(t *testing.T) {
	repo := grantFixture(t, `{"commands":{"go":{}}}`, "go")
	if got := CodexGrantsEnv(userHome(), repo); got != "" {
		t.Errorf("no grants = %q, want empty", got)
	}
	repo = grantFixture(t, `{"commands":{"go":{"allow":true}}}`, "go")
	if err := os.Mkdir(OverlayPath(repo), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := CodexGrantsEnv(userHome(), repo); got != "" {
		t.Errorf("unreadable overlay = %q, want empty", got)
	}
}

func TestCodexGrantsGarbageReadsNil(t *testing.T) {
	repo := grantFixture(t, "", "go")
	for _, env := range []string{"", "not json", "{}", "[]", `{"grants":["go"]}`,
		`{"repo":` + strconv.Quote(repo) + `,"grants":["go"]}`} {
		if got := CodexGrantsFrom(env, ShimDir(repo)); got != nil {
			t.Errorf("%q = %v, want nil", env, got)
		}
	}
}

func TestResolvesToShim(t *testing.T) {
	root := t.TempDir()
	shim := filepath.Join(root, "shim")
	other := filepath.Join(root, "other")
	for _, d := range []string{shim, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(dir, name string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	put(shim, "go", 0o755)
	path := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }

	if !ResolvesToShim(path(shim, other), shim, "go") {
		t.Error("shim first should resolve")
	}
	put(other, "go", 0o755)
	if ResolvesToShim(path(other, shim), shim, "go") {
		t.Error("another go ahead of the shim must not resolve")
	}
	if ResolvesToShim(path(shim), shim, "python3") {
		t.Error("no shim must not resolve")
	}
	// A non-executable file ahead is passed over, as exec would.
	put(other, "tool", 0o644)
	put(shim, "tool", 0o755)
	if !ResolvesToShim(path(other, shim), shim, "tool") {
		t.Error("non-executable file ahead should be passed over")
	}
}

func TestResolvesToShimRefusals(t *testing.T) {
	shim := filepath.Join(t.TempDir(), "bin")
	other := t.TempDir()
	cwd := t.TempDir()
	for _, f := range []string{filepath.Join(shim, "go"), filepath.Join(other, "go"), filepath.Join(cwd, "go")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(shim, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shim, "sub", "go"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(cwd))
	sep := string(os.PathListSeparator)
	rel := filepath.Base(cwd)
	for _, c := range []struct {
		name, path, tool string
		want             bool
	}{
		{"shim first", shim + sep + other, "go", true},
		{"another dir first", other + sep + shim, "go", false},
		{"relative entry first", rel + sep + shim, "go", false},
		{"tool with a slash", shim, "sub/go", false},
		{"tool climbing out", shim, "../bin/go", false},
		{"empty tool", shim, "", false},
	} {
		if got := ResolvesToShim(c.path, shim, c.tool); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestResolvesToShimRelativeEntryInCwd(t *testing.T) {
	shim := filepath.Join(t.TempDir(), "bin")
	cwd := t.TempDir()
	for _, f := range []string{filepath.Join(shim, "go"), filepath.Join(cwd, "go")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(cwd)
	sep := string(os.PathListSeparator)
	for _, path := range []string{"." + sep + shim, sep + shim} {
		if ResolvesToShim(path, shim, "go") {
			t.Errorf("PATH %q: a relative entry holding go comes first, want refused", path)
		}
	}
}

func TestFileSumRefusesIrregularFiles(t *testing.T) {
	if _, err := fileSum("/dev/null"); err == nil {
		t.Error("a character device has a sum, want an error")
	}
	if _, err := fileSum(t.TempDir()); err == nil {
		t.Error("a directory has a sum, want an error")
	}
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := fileSum(f); err != nil {
		t.Errorf("regular file: %v", err)
	}
}

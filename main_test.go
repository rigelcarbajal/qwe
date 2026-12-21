package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary act as qwe, so tests run the real program.
func TestMain(m *testing.M) {
	if os.Getenv("QWE_TEST_RUN") == "1" {
		os.Exit(start())
	}
	os.Exit(m.Run())
}

// sandbox is an isolated home folder.
type sandbox struct {
	t    *testing.T
	home string
	env  []string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	home := t.TempDir()
	// Read-only folders would stop TempDir from cleaning up.
	t.Cleanup(func() {
		_ = filepath.WalkDir(home, func(path string, d fs.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = os.Chmod(path, 0o755)
			}
			return nil
		})
	})
	return &sandbox{t: t, home: home, env: []string{
		// Shells set PWD. On macOS it matters: the temporary folder is behind a symlink.
		"PWD=" + home,
		"QWE_TEST_RUN=1", "GORACE=atexit_sleep_ms=0", "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"PATH=" + os.Getenv("PATH"), "SHELL=/bin/bash", "TZ=UTC",
	}}
}

func (s *sandbox) path(rel string) string { return filepath.Join(s.home, rel) }

func (s *sandbox) command(args ...string) *exec.Cmd {
	s.t.Helper()
	self, err := os.Executable()
	if err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.CommandContext(s.t.Context(), self, args...)
	cmd.Dir, cmd.Env = s.home, s.env
	return cmd
}

type output struct {
	stdout, stderr string
	code           int
}

func (s *sandbox) run(args ...string) output {
	s.t.Helper()
	return s.finish(s.command(args...))
}

func (s *sandbox) finish(cmd *exec.Cmd) output {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
		s.t.Fatal(err)
	}
	return output{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

func (s *sandbox) ok(args ...string) string {
	s.t.Helper()
	return s.fails(0, "", args...).stdout
}

// fails checks the exit code and that stderr mentions the given text.
func (s *sandbox) fails(code int, stderr string, args ...string) output {
	s.t.Helper()
	out := s.run(args...)
	if out.code != code || !strings.Contains(out.stderr, stderr) {
		s.t.Fatalf("qwe %q: code %d, want %d and %q\nstdout: %s\nstderr: %s", args, out.code, code, stderr, out.stdout, out.stderr)
	}
	return out
}

func (s *sandbox) write(files map[string]string) {
	s.t.Helper()
	for name, content := range files {
		path := s.path(name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *sandbox) missing(rel string) {
	s.t.Helper()
	if _, err := os.Lstat(s.path(rel)); !errors.Is(err, fs.ErrNotExist) {
		s.t.Errorf("%s exists (%v)", rel, err)
	}
}

// tree describes everything under a folder except qwe's own files.
func (s *sandbox) tree(rel string) map[string]string {
	s.t.Helper()
	root, found := s.path(rel), map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil || d.Name() == ".qwe" {
			return err
		}
		text := info.Mode().String()
		switch {
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text += " " + info.ModTime().UTC().String() + " " + string(data)
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			text += " " + target
		}
		found[strings.TrimPrefix(path, root)] = text
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

type listing struct {
	Spaces []struct {
		Name, Path         string
		Default, Available bool
		Untracked          []string
		Projects           []struct {
			ID, Name, State, Path string
			Number                int
			Created               time.Time
		}
	}
}

// projects returns "space/name state" by number.
func (s *sandbox) projects() map[int]string {
	s.t.Helper()
	found := map[int]string{}
	for _, space := range s.list().Spaces {
		for _, p := range space.Projects {
			if old, ok := found[p.Number]; ok {
				s.t.Errorf("number %d is used by %s and %s", p.Number, old, p.Name)
			}
			found[p.Number] = space.Name + "/" + p.Name + " " + p.State
		}
	}
	return found
}

func (s *sandbox) list() listing {
	s.t.Helper()
	var l listing
	if err := json.Unmarshal([]byte(s.ok("ls", "-a", "--json")), &l, json.MatchCaseInsensitiveNames(true)); err != nil {
		s.t.Fatal(err)
	}
	return l
}

func (s *sandbox) wantProjects(want map[int]string) {
	s.t.Helper()
	if got := s.projects(); !maps.Equal(got, want) {
		s.t.Errorf("projects = %v, want %v", got, want)
	}
}

func (s *sandbox) clean(space string) {
	s.t.Helper()
	left, err := filepath.Glob(filepath.Join(s.path(space), ".qwe-tmp-*"))
	if err != nil || len(left) > 0 {
		s.t.Errorf("work folders left: %v, %v", left, err)
	}
}

// richProject has what archives and copies tend to lose.
func (s *sandbox) richProject(rel string) {
	s.t.Helper()
	s.write(map[string]string{
		rel + "/main.go": "package main", rel + "/.env": "SECRET=1", rel + "/empty": "",
		rel + "/módulo ñ/設計.txt": "text", rel + "/locked/file": "read-only folder",
		rel + "/" + strings.Repeat("long/", 40) + "deep.txt": "deep",
	})
	err := errors.Join(
		os.Mkdir(s.path(rel+"/empty-folder"), 0o755),
		os.Symlink("main.go", s.path(rel+"/link")),
		os.Symlink("/usr/bin/env", s.path(rel+"/absolute")),
		os.Symlink("missing", s.path(rel+"/dangling")),
		os.Chmod(s.path(rel+"/main.go"), 0o755),
		os.Chmod(s.path(rel+"/.env"), 0o600),
		os.Chtimes(s.path(rel+"/main.go"), time.Now(), time.Date(2020, 1, 2, 3, 4, 5, 678, time.UTC)),
		os.Chmod(s.path(rel+"/locked"), 0o555),
	)
	if err != nil {
		s.t.Fatal(err)
	}
}

func TestLifecycle(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/api/a.txt": "a", "work/billing/b.txt": "b", "work/note.txt": "", "work/.hidden/x": ""})

	if out := s.ok("space", "add", "work"); !strings.Contains(out, "2 untracked folders") {
		t.Errorf("space add = %q", out)
	}
	s.ok("space", "add", "work", "--all")
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/billing active"})
	if out := s.ok("space", "add", "work", "--all"); !strings.Contains(out, "Nothing to change") {
		t.Errorf("repeated space add = %q", out)
	}
	if out := s.ok("ls"); out != "work  "+s.path("work")+"  default\n   1  api\n   2  billing\n" {
		t.Errorf("ls = %q", out)
	}

	s.richProject("work/rich")
	s.ok("add", "work/rich")
	before := s.tree("work/rich")
	if out := s.ok("archive", "rich"); !strings.Contains(out, "Undo: qwe restore rich") {
		t.Errorf("archive = %q", out)
	}
	s.missing("work/rich")
	s.clean("work")
	s.fails(3, "is archived", "go", "rich")
	s.ok("restore", "3")
	if after := s.tree("work/rich"); !maps.Equal(before, after) {
		t.Errorf("restored tree differs:\n%v\n%v", before, after)
	}
	s.missing("work/.qwe-archive")
	s.clean("work")

	s.ok("mv", "rich", "renamed")
	s.ok("archive", "renamed")
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/billing active", 3: "work/renamed archived"})
	s.fails(3, "is not archived", "rm", "api", "--yes")
	s.fails(2, "--yes", "rm", "renamed")
	s.ok("rm", "renamed", "--yes")
	if out := s.ok("new", "fresh"); !strings.Contains(out, "qwe go 4") {
		t.Errorf("a number was reused: %q", out)
	}

	s.ok("untrack", "api")
	s.missing("work/api/.qwe")
	s.ok("add", "work/api")
	s.wantProjects(map[int]string{2: "work/billing active", 4: "work/fresh active", 5: "work/api active"})
}

func TestReferences(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	s.ok("space", "add", "personal")
	for _, name := range []string{"work/api", "personal/api", "work/billing", "work/bill"} {
		s.ok("new", name)
	}
	out := s.fails(4, "matches 2 projects", "go", "api")
	if !strings.Contains(out.stderr, "2  personal/api") || !strings.Contains(out.stderr, "full name: qwe go 1") {
		t.Errorf("stderr = %q", out.stderr)
	}
	for ref, want := range map[string]string{
		"2": "personal/api", "work/api": "work/api", "work/": "work", "bill": "work/bill", "billi": "work/billing",
	} {
		if got := s.ok("go", ref); got != s.path(want)+"\n" {
			t.Errorf("go %s = %q", ref, got)
		}
	}
	s.fails(4, "matches 2 projects", "go", "b")
	s.fails(3, "no project matches", "go", "nope")
	s.fails(3, "no space is named", "go", "nope/api")
	s.fails(2, "terminal", "go")
	s.fails(2, "is a space", "archive", "work/")
}

func TestNamesAndUsage(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.fails(3, "no default space", "new", "api")
	s.ok("space", "add", "work")
	for _, name := range []string{"123", ".hidden", "a/b/c", "work/", "bad\nname", "work/.."} {
		if out := s.run("new", name); out.code != 2 && out.code != 3 {
			t.Errorf("new %q: code %d, %s", name, out.code, out.stderr)
		}
	}
	s.fails(2, "starts with a dash", "new", "--", "-x")
	s.fails(2, "unknown command", "frobnicate")
	s.fails(2, "usage: qwe new <name>", "new")
	s.fails(2, "not defined", "ls", "--nope")
	s.ok("new", "api")
	s.fails(5, "already exists", "new", "api")
	s.ok("ls", "-la")
	s.ok("--json", "ls")
	for _, args := range [][]string{nil, {"help"}, {"help", "space", "add"}, {"archive", "--help"}, {"--help"}, {"--version"}, {"skill"}} {
		if s.ok(args...) == "" {
			t.Errorf("qwe %v printed nothing", args)
		}
	}
}

func TestSpaces(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/2024/x": "", "work/api/x": "", "work/broken/.qwe": "garbage"})
	out := s.fails(0, "only digits", "space", "add", "work", "--all")
	if !strings.Contains(out.stderr, "damaged") {
		t.Errorf("stderr = %q", out.stderr)
	}
	s.fails(5, "nested", "space", "add", "work/api")
	s.fails(5, "nested", "space", "add", "work/new/deeper")
	s.missing("work/new")
	s.fails(5, "already exists", "space", "add", "other/work")
	s.missing("other")
	s.fails(2, "home folder", "space", "add", ".")
	s.fails(2, "home folder", "space", "add", "/")
	s.ok("space", "add", "other/work", "--name", "work2")

	s.ok("space", "untrack", "work")
	if l := s.list(); len(l.Spaces) != 1 || l.Spaces[0].Default {
		t.Errorf("spaces = %+v", l.Spaces)
	}
	s.fails(3, "no default space", "new", "x")
	s.ok("space", "add", "work")
	s.wantProjects(map[int]string{1: "work/api active"})
	s.ok("space", "default", "work")

	// A disconnected disk.
	if err := os.Rename(s.path("work"), s.path("gone")); err != nil {
		t.Fatal(err)
	}
	if out := s.ok("ls"); !strings.Contains(out, "default  unavailable") {
		t.Errorf("ls = %q", out)
	}
	s.fails(3, "unavailable", "new", "x")
	s.fails(3, "unavailable", "go", "api")
}

func TestAdd(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"app/x": "1", "lib/x": "2", "file": "", "outer/space/api/src/x": "3"})
	s.ok("space", "add", "outer/space", "--name", "work")

	s.ok("add", "app")
	s.missing("app")
	s.ok("add", "lib", "work/copy", "--copy")
	if s.tree("lib")["/x"] == "" || s.tree("outer/space/copy")["/x"] == "" {
		t.Error("--copy lost a side")
	}
	s.missing("lib/.qwe")
	if out := s.ok("add", "outer/space/app"); !strings.Contains(out, "Already tracked") {
		t.Errorf("add = %q", out)
	}
	s.ok("add", "outer/space/app", "work/twin", "--copy")
	s.wantProjects(map[int]string{1: "work/app active", 2: "work/copy active", 3: "work/twin active"})

	s.fails(5, "already exists", "add", "lib", "work/app")
	s.fails(3, "does not exist", "add", "nope")
	s.fails(2, "qwe import", "add", "file")
	s.fails(2, "home folder", "add", ".")
	s.fails(2, "disk root", "add", "/")
	s.fails(2, "contains the space", "add", "outer")
	s.fails(2, "qwe configuration", "add", ".config")
	s.fails(2, "inside a project", "add", "outer/space/api/src")
	if err := os.Symlink(s.path("lib"), s.path("shortcut")); err != nil {
		t.Fatal(err)
	}
	s.fails(2, "not a folder", "add", "shortcut")
}

// otherDisk returns a folder on a different disk than the home folder.
func otherDisk(t *testing.T, home string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "qwe-test-")
	if err != nil {
		t.Skip("needs a second disk")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	probe := filepath.Join(home, "probe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(probe, filepath.Join(dir, "probe")); !errors.Is(err, syscall.EXDEV) {
		t.Skip("needs a second disk")
	}
	return dir
}

func TestAcrossDisks(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	other := otherDisk(t, s.home)
	s.richProject("app")
	want := s.tree("app")
	s.ok("space", "add", filepath.Join(other, "disk"))
	s.ok("space", "add", "work")
	s.ok("add", "app")
	s.missing("app")
	s.ok("mv", "app", "work/")
	s.wantProjects(map[int]string{1: "work/app active"})
	if got := s.tree("work/app"); !maps.Equal(got, want) {
		t.Errorf("tree differs:\n%v\n%v", got, want)
	}
	if left, err := os.ReadDir(filepath.Join(other, "disk")); err != nil || len(left) > 0 {
		t.Errorf("left on the other disk: %v, %v", left, err)
	}
}

// sameOnDisk skips the test on disks that keep the two names apart, as most
// Linux disks do.
func (s *sandbox) sameOnDisk(name, other string) {
	s.t.Helper()
	s.write(map[string]string{"probe/" + name: ""})
	if _, err := os.Stat(s.path("probe/" + other)); err != nil {
		s.t.Skipf("this disk keeps %q and %q apart", name, other)
	}
}

func TestLetterCase(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.sameOnDisk("a", "A")
	s.write(map[string]string{"work/api/x": "", "work/loose/x": ""})
	s.ok("space", "add", "personal")
	s.ok("space", "add", "work")
	s.ok("space", "add", "WORK", "--all")
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/loose active"})
	s.fails(5, "nested", "space", "add", "WORK/api")
	s.ok("new", "work/web")
	for _, ref := range []string{"API", "WORK/api", "1"} {
		if got := s.ok("go", ref); got != s.path("work/api")+"\n" {
			t.Errorf("go %s = %q", ref, got)
		}
	}
	s.ok("ls", "WORK")
	cmd := s.command("new", "here")
	cmd.Dir = s.path("WORK")
	cmd.Env = slices.Concat(s.env, []string{"PWD=" + cmd.Dir})
	if out := s.finish(cmd); out.code != 0 {
		t.Fatalf("new = %+v", out)
	}
	s.ok("mv", "api", "Api")
	s.wantProjects(map[int]string{1: "work/Api active", 2: "work/loose active", 3: "work/web active", 4: "work/here active"})
}

func TestAccents(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	const typed, stored = "dise\u00f1o", "disen\u0303o"
	s.sameOnDisk(stored, typed)
	s.write(map[string]string{"work/" + stored + "/x": "", stored + "/web/x": ""})
	s.ok("space", "add", "work", "--all")
	s.ok("space", "add", stored, "--all")
	if got := s.ok("go", typed); got != s.path("work/"+stored)+"\n" {
		t.Errorf("go = %q", got)
	}
	s.ok("go", "work/"+typed)
	s.ok("go", typed+"/web")
	s.ok("ls", typed)
	s.fails(5, "already exists", "new", "work/"+typed)
	s.ok("archive", typed)
	s.ok("restore", "1")
}

func TestNameConflicts(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	s.ok("new", "api")
	s.ok("archive", "api")
	s.fails(0, "also named api", "new", "api")
	s.fails(5, "--as", "restore", "api")
	s.ok("new", "web")
	s.fails(5, "already exists", "mv", "web", "api")
	s.ok("archive", "api")
	s.fails(4, "matches 2 projects", "restore", "api")
	s.ok("restore", "1")
	s.ok("restore", "2", "--as", "api-2")
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/api-2 active", 3: "work/web active"})
}

func TestMoveComputer(t *testing.T) {
	t.Parallel()
	old, fresh := newSandbox(t), newSandbox(t)
	outside := t.TempDir()
	old.richProject("code/work/api")
	old.write(map[string]string{"code/work/old/x": "old", "code/work/web/node_modules/lib/x": "big", "code/work/web/x": "web"})
	old.ok("space", "add", "code/work", "--all")
	old.ok("archive", "old")
	old.ok("space", "add", filepath.Join(outside, "blog"))
	old.ok("new", "blog/post")
	old.write(map[string]string{"code/work/loose.txt": "", "code/work/later/x": ""})

	out := old.fails(0, "work/later (untracked folder)", "export", "--all", "--slim", "-o", ".")
	if !strings.Contains(out.stderr, "loose files: 1") || !strings.Contains(out.stderr, "not encrypted") || !strings.Contains(out.stdout, "node_modules") {
		t.Errorf("export = %+v", out)
	}
	files, err := filepath.Glob(old.path("qwe-export-*.tar.gz"))
	if err != nil || len(files) != 1 {
		t.Fatalf("exports = %v, %v", files, err)
	}
	old.ok("export", "api", "-o", ".")
	if _, err := os.Stat(strings.TrimSuffix(files[0], ".tar.gz") + "-2.tar.gz"); err != nil {
		t.Error("a second export did not get its own name:", err)
	}

	fresh.ok("import", files[0], "--dry-run")
	fresh.missing("code")
	res := fresh.fails(0, "points outside the project: api/absolute", "import", files[0])
	if !strings.Contains(res.stderr, "qwe setup") {
		t.Errorf("import did not offer setup: %q", res.stderr)
	}
	if got, want := fresh.projects(), old.projects(); !maps.Equal(got, want) {
		t.Errorf("projects = %v, want %v", got, want)
	}
	want := old.tree("code/work/api")
	delete(want, "/absolute")
	if got := fresh.tree("code/work/api"); !maps.Equal(got, want) {
		t.Errorf("tree differs:\n%v\n%v", got, want)
	}
	l := fresh.list()
	if !l.Spaces[0].Default || l.Spaces[0].Path != fresh.path("code/work") || l.Spaces[1].Path != fresh.path("blog") {
		t.Errorf("spaces = %+v", l.Spaces)
	}
	fresh.missing("code/work/web/node_modules")
	fresh.ok("restore", "old")
	if out := fresh.ok("import", files[0]); strings.Count(out, "already here") != 4 {
		t.Errorf("repeated import = %q", out)
	}

	// A computer that already uses those names and numbers.
	busy := newSandbox(t)
	busy.ok("space", "add", "mine")
	busy.ok("new", "api")
	out = busy.fails(5, "1 project could not be imported", "import", files[0], "mine/")
	if !strings.Contains(out.stdout, "Skipped mine/api: the name is taken") {
		t.Errorf("import = %q", out.stdout)
	}
	if got := busy.projects(); len(got) != 4 || got[1] != "mine/api active" {
		t.Errorf("projects = %v", got)
	}
	renumbered := newSandbox(t)
	renumbered.ok("space", "add", "mine")
	renumbered.ok("new", "first")
	if out := renumbered.ok("import", files[0]); !strings.Contains(out, "is now number 5; 1 was in use") {
		t.Errorf("import = %q", out)
	}
}

func TestExportErrors(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	s.ok("new", "api")
	s.fails(2, "-o <folder>", "export", "api")
	s.fails(2, "--all", "export", "-o", ".")
	s.fails(3, "does not exist", "export", "api", "-o", "usb")
	s.fails(2, "which is being exported", "export", "api", "-o", "work/api")
}

// member is one entry of a hand-made archive.
type member struct {
	tar.Header
	content string
}

func gzipped(t *testing.T, members []member) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, m := range members {
		m.Size, m.Mode = int64(len(m.content)), 0o644
		if err := w.WriteHeader(&m.Header); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(m.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportPlain(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"app-main/main.go", "app-main/sub/x", "__MACOSX/._x"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	s.write(map[string]string{"app.zip": buf.String(), "text.zip": "nope"})
	s.ok("import", "app.zip")
	if got := slices.Sorted(maps.Keys(s.tree("work/app-main"))); !slices.Equal(got, []string{"", "/main.go", "/sub", "/sub/x"}) {
		t.Errorf("files = %v", got)
	}
	s.fails(5, "work/<name>", "import", "app.zip")
	s.ok("import", "app.zip", "work/other")
	s.fails(2, "not a .zip or .tar.gz", "import", "text.zip")
	s.fails(3, "does not exist", "import", "nope.zip")

	s.write(map[string]string{"flat.tar.gz": string(gzipped(t, []member{{Name: "a"}, {Name: "b"}}))})
	s.ok("import", "flat.tar.gz")
	s.wantProjects(map[int]string{1: "work/app-main active", 2: "work/other active", 3: "work/flat active"})
}

func TestImportHostile(t *testing.T) {
	t.Parallel()
	valid := gzipped(t, []member{{Name: "app/a"}, {Name: "app/b"}})
	flipped := bytes.Clone(valid)
	flipped[len(flipped)-6] ^= 0xff
	tests := []struct {
		name string
		data []byte
	}{
		{"parent path", gzipped(t, []member{{Name: "app/ok"}, {Name: "app/../../evil"}})},
		{"absolute path", gzipped(t, []member{{Name: "/tmp/evil"}})},
		{"device", gzipped(t, []member{{Name: "app/dev", Typeflag: tar.TypeChar}})},
		{"hard link outside", gzipped(t, []member{{Name: "app/l", Typeflag: tar.TypeLink, Linkname: "../../evil"}})},
		{"write through link", gzipped(t, []member{{Name: "app/l", Typeflag: tar.TypeSymlink, Linkname: "sub"}, {Name: "app/l/evil"}})},
		{"same file twice", gzipped(t, []member{{Name: "app/a"}, {Name: "app/a"}})},
		{"truncated", valid[:len(valid)-20]},
		{"wrong checksum", flipped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			s.ok("space", "add", "work")
			s.write(map[string]string{"app.tar.gz": string(tt.data)})
			s.fails(1, "error:", "import", "app.tar.gz")
			s.wantProjects(map[int]string{})
			s.clean("work")
			s.missing("evil")
			s.missing("work/app")
		})
	}
}

func TestImportLinks(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	link := func(name, target string) member {
		return member{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}
	}
	s.write(map[string]string{"app.tar.gz": string(gzipped(t, []member{
		{Name: "app/dir/file"},
		link("app/good", "dir/file"), link("app/dir/up", "../good"),
		link("app/out", "../../secret"), link("app/abs", "/etc/passwd"), link("app/trick", "dir/../../x"),
	}))})
	out := s.run("import", "app.tar.gz")
	if out.code != 0 || strings.Count(out.stderr, "points outside") != 3 {
		t.Errorf("import = %+v", out)
	}
	if got := slices.Sorted(maps.Keys(s.tree("work/app"))); !slices.Equal(got, []string{"", "/dir", "/dir/file", "/dir/up", "/good"}) {
		t.Errorf("files = %v", got)
	}
}

func TestHostileManifest(t *testing.T) {
	t.Parallel()
	const id = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	manifest := func(space, path, name, id string) member {
		return member{Name: "manifest.json", content: `{"format":"qwe-export","version":1,"created":"2026-01-01T00:00:00Z",
			"spaces":[{"name":"` + space + `","path":"` + path + `"}],
			"projects":[{"space":"` + space + `","state":"active","meta":{"id":"` + id + `","number":7,"name":"` + name + `"}}]}`}
	}
	tests := []struct {
		name  string
		h     []member
		code  int
		where string
	}{
		{"hidden space folder", []member{manifest("fish", ".config/fish", "conf.d", id), {Name: "projects/" + id + "/x"}}, 0, "fish/conf.d/x"},
		{"space outside home", []member{manifest("out", "../../out", "app", id), {Name: "projects/" + id + "/x"}}, 0, "out/app/x"},
		{"macOS Library", []member{manifest("lib", "Library", "LaunchAgents", id), {Name: "projects/" + id + "/x"}}, 0, "lib/LaunchAgents/x"},
		{"space name is a path", []member{manifest("../up", "", "app", id), {Name: "projects/" + id + "/x"}}, 2, ""},
		{"project name is a path", []member{manifest("work", "work", "../../app", id), {Name: "projects/" + id + "/x"}}, 5, ""},
		{"ID is a path", []member{manifest("work", "work", "app", "../evil"), {Name: "projects/evil/x"}}, 1, ""},
		{"unknown space", []member{{Name: "manifest.json", content: `{"format":"qwe-export","version":1,"spaces":[{"name":"work"}],"projects":[{"space":"x"}]}`}}, 1, ""},
		{"entry not in manifest", []member{manifest("work", "work", "app", id), {Name: "extra"}}, 1, ""},
		{"project missing", []member{manifest("work", "work", "app", id)}, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			s.write(map[string]string{"e.tar.gz": string(gzipped(t, tt.h))})
			s.fails(tt.code, "", "import", "e.tar.gz")
			if tt.where != "" {
				if _, err := os.Stat(s.path(tt.where)); err != nil {
					t.Error(err)
				}
			} else if len(s.projects()) > 0 {
				t.Errorf("projects = %v", s.projects())
			}
			if tt.code == 1 {
				s.missing("work")
			}
		})
	}
}

func TestDamagedArchive(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/api/x": strings.Repeat("content ", 1000)})
	s.ok("space", "add", "work", "--all")
	s.ok("archive", "api")
	file := s.list().Spaces[0].Projects[0].Path
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s.fails(1, "damaged", "restore", "api")
	s.missing("work/api")
	s.clean("work")
	s.wantProjects(map[int]string{1: "work/api archived"})
}

func TestDoctor(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/api/x": "", "work/.qwe-tmp-old/x": ""})
	s.ok("space", "add", "work", "--all")
	if err := os.CopyFS(s.path("work/api-copy"), os.DirFS(s.path("work/api"))); err != nil {
		t.Fatal(err)
	}
	s.fails(4, "matches 2 projects", "go", "1")
	s.fails(2, "--yes", "doctor")
	if out := s.ok("doctor", "--dry-run"); !strings.Contains(out, "work/api-copy has the same ID as work/api") {
		t.Errorf("doctor = %q", out)
	}
	if out := s.ok("doctor", "--yes"); !strings.Contains(out, "Fixed 2 problems") {
		t.Errorf("doctor = %q", out)
	}
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/api-copy active"})
	s.clean("work")
	if out := s.ok("doctor"); out != "No problems found.\n" {
		t.Errorf("doctor = %q", out)
	}

	// A copied space, archives included.
	s.ok("archive", "api")
	if err := os.CopyFS(s.path("copy"), os.DirFS(s.path("work"))); err != nil {
		t.Fatal(err)
	}
	s.ok("space", "add", "copy")
	s.ok("doctor", "--yes")
	if got := s.projects(); len(got) != 4 {
		t.Errorf("projects = %v", got)
	}
	s.ok("restore", "copy/api")
	s.ok("restore", "work/api")
}

func TestHandMadeChanges(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	s.ok("space", "add", "personal")
	for _, name := range []string{"a", "b", "c"} {
		s.ok("new", "work/"+name)
	}
	if err := errors.Join(
		os.Rename(s.path("work/a"), s.path("personal/moved")),
		os.RemoveAll(s.path("work/b")),
		os.Remove(s.path("work/c/.qwe")),
	); err != nil {
		t.Fatal(err)
	}
	s.wantProjects(map[int]string{1: "personal/moved active"})
	if out := s.ok("ls"); !strings.Contains(out, "   1 untracked folder\n") {
		t.Errorf("ls = %q", out)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/api/x": "", "work/old/x": "", "app/x": "", "extra/x": ""})
	s.ok("space", "add", "work", "--all")
	s.ok("archive", "old")
	s.ok("export", "api", "-o", ".")
	export, err := filepath.Glob(s.path("qwe-export-*"))
	if err != nil {
		t.Fatal(err)
	}
	before := s.tree(".")
	for _, args := range [][]string{
		{"new", "x"},
		{"add", "app"},
		{"add", "app", "--copy"},
		{"archive", "api"},
		{"restore", "old"},
		{"rm", "old"},
		{"mv", "api", "new"},
		{"untrack", "api"},
		{"export", "--all", "-o", "."},
		{"import", export[0]},
		{"space", "add", "fresh"},
		{"space", "add", "extra", "--all"},
		{"space", "default", "work"},
		{"space", "untrack", "work"},
		{"setup"},
		{"doctor"},
		{"uninstall", "--clean"},
	} {
		s.ok(append(args, "--dry-run")...)
		s.ok(append(args, "--dry-run", "--json")...)
	}
	if after := s.tree("."); !maps.Equal(before, after) {
		t.Error("a dry run changed the disk")
	}
	s.wantProjects(map[int]string{1: "work/api active", 2: "work/old archived"})
}

func TestSetupAndUninstall(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.env = append(s.env, "SHELL=/bin/zsh") // Its file is the same on every system.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	s.write(map[string]string{"dotfiles/zshrc": "alias ll='ls -l'\n", ".claude/settings.json": "{}", "bin/qwe": ""})
	program := s.path("bin/qwe")
	if err := errors.Join(
		os.WriteFile(program, data, 0o755), os.Chmod(program, 0o755),
		os.Symlink(s.path("dotfiles/zshrc"), s.path(".zshrc")),
	); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) output {
		cmd := s.command(args...)
		cmd.Path = program
		return s.finish(cmd)
	}
	before := s.tree(".claude")
	if out := run("setup"); out.code != 2 {
		t.Errorf("setup without a terminal = %+v", out)
	}
	if out := run("setup", "--yes"); out.code != 0 {
		t.Fatalf("setup = %+v", out)
	}
	if out := run("setup", "--yes"); !strings.Contains(out.stdout, "Everything is set up.") {
		t.Errorf("second setup = %+v", out)
	}
	if _, err := os.Stat(s.path(".claude/skills/qwe/SKILL.md")); err != nil {
		t.Error(err)
	}
	s.ok("new", "api")
	s.ok("new", "old")
	s.ok("archive", "old")

	if out := run("uninstall"); out.code != 2 {
		t.Errorf("uninstall without a terminal = %+v", out)
	}
	out := run("uninstall", "--clean", "--yes")
	if out.code != 0 || !strings.Contains(out.stdout, ".tar.gz") {
		t.Fatalf("uninstall = %+v", out)
	}
	s.missing("bin/qwe")
	s.missing(".config/qwe")
	s.missing(".claude/skills/qwe")
	s.missing("projects/api/.qwe")
	if got, err := os.ReadFile(s.path("dotfiles/zshrc")); err != nil || string(got) != "alias ll='ls -l'\n" {
		t.Errorf("zshrc = %q, %v", got, err)
	}
	if _, ok := before["/settings.json"]; !ok || s.tree(".claude")["/settings.json"] != before["/settings.json"] {
		t.Error("the agent's own settings changed")
	}
	if archives, err := filepath.Glob(s.path("projects/.qwe-archive/*.tar.gz")); err != nil || len(archives) != 1 {
		t.Errorf("archives = %v, %v", archives, err)
	}
}

// The installed function must change the folder of a real shell.
func TestShellFunction(t *testing.T) {
	t.Parallel()
	for shell, status := range map[string]string{"bash": "$?", "zsh": "$?", "fish": "$status"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			program, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(shell + " is not installed")
			}
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			s := newSandbox(t)
			s.write(map[string]string{"bin/x": ""})
			if err := os.Symlink(self, s.path("bin/qwe")); err != nil {
				t.Fatal(err)
			}
			s.env = append(s.env, "SHELL="+program, "PATH="+s.path("bin")+":"+os.Getenv("PATH"))
			var result struct{ Shell struct{ File string } }
			if err := json.Unmarshal([]byte(s.ok("setup", "--yes", "--json")), &result, json.MatchCaseInsensitiveNames(true)); err != nil {
				t.Fatal(err)
			}
			s.ok("new", "my api")
			script := "source '" + result.Shell.File + "'; qwe go my; pwd; qwe go nope; echo code " + status + "; qwe go --help"
			cmd := exec.CommandContext(t.Context(), program, "-c", script)
			cmd.Dir, cmd.Env = s.home, s.env
			out := s.finish(cmd)
			if !strings.HasPrefix(out.stdout, s.path("projects/my api")+"\ncode 3\nJump to a project.\n\nUsage: qwe go") {
				t.Errorf("%s = %+v", shell, out)
			}
		})
	}
}

func bigProject(t *testing.T, s *sandbox) string {
	t.Helper()
	data := make([]byte, 16<<20)
	_, _ = rand.NewChaCha8([32]byte{}).Read(data)
	s.write(map[string]string{"work/big/data": string(data), "work/big/z": "last"})
	s.ok("space", "add", "work", "--all")
	return string(data)
}

func TestInterruption(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		signal os.Signal
	}{{"ctrl+c", os.Interrupt}, {"kill", os.Kill}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			data := bigProject(t, s)
			cmd := s.command("archive", "big")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			for {
				if started, _ := filepath.Glob(s.path("work/.qwe-tmp-*/archive.tar.gz")); len(started) > 0 {
					break
				}
				if ctx.Err() != nil {
					t.Fatal("the archive never started")
				}
				time.Sleep(time.Millisecond)
			}
			if err := cmd.Process.Signal(tt.signal); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("it was not interrupted")
			}
			if tt.signal == os.Interrupt {
				if !strings.Contains(stderr.String(), "canceled") {
					t.Errorf("stderr = %q", stderr.String())
				}
				s.clean("work")
			} else {
				s.ok("doctor", "--yes")
				s.clean("work")
			}
			s.wantProjects(map[int]string{1: "work/big active"})
			if got, err := os.ReadFile(s.path("work/big/data")); err != nil || string(got) != data {
				t.Error("the project was damaged", err)
			}
		})
	}
}

// A limit on file size fails writes the way a full disk does.
func TestFullDisk(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	bigProject(t, s)
	cmd := s.command()
	script := `ulimit -f 2000; exec "$0" "$@"`
	for _, args := range [][]string{{"archive", "big"}, {"export", "big", "-o", "."}, {"add", "work/big", "work/two", "--copy"}} {
		limited := exec.CommandContext(t.Context(), "sh", append([]string{"-c", script, cmd.Path}, args...)...)
		limited.Dir, limited.Env = s.home, s.env
		if out := s.finish(limited); out.code != 1 {
			t.Errorf("%v = %+v", args, out)
		}
	}
	s.clean("work")
	s.clean(".")
	s.wantProjects(map[int]string{1: "work/big active"})
	if files, err := filepath.Glob(s.path("qwe-export-*")); err != nil || len(files) > 0 {
		t.Errorf("exports = %v, %v", files, err)
	}
}

func TestConcurrentCommands(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.ok("space", "add", "work")
	const n = 8
	codes := make(chan output, n)
	for i := range n {
		cmd := s.command("new", "p-"+string(rune('a'+i)))
		go func() {
			out, err := cmd.CombinedOutput()
			codes <- output{stdout: string(out), code: cmd.ProcessState.ExitCode()}
			_ = err // The exit code says the same.
		}()
	}
	for range n {
		if out := <-codes; out.code != 0 {
			t.Errorf("new = %+v", out)
		}
	}
	if got := s.projects(); len(got) != n {
		t.Errorf("projects = %v", got)
	}
}

func TestTerminalEscapes(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.write(map[string]string{"work/evil\x1b[31m/x": ""})
	s.ok("space", "add", "work")
	if out := s.ok("ls", "-a"); strings.Contains(out, "\x1b") {
		t.Errorf("ls = %q", out)
	}
	s.ok("ls", "-a", "--json")
}

func TestSkillMatchesProgram(t *testing.T) {
	t.Parallel()
	if lines := strings.Count(skill, "\n"); lines >= 100 {
		t.Errorf("the skill has %d lines", lines)
	}
	s := newSandbox(t)
	for _, m := range regexp.MustCompile(`(?m)^qwe (space \w+|\w+)`).FindAllStringSubmatch(skill, -1) {
		s.ok(append([]string{"help"}, strings.Fields(m[1])...)...)
	}
}

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The fake release holds a script in place of qwe, and the fake curl reads it
// from disk, so the installer runs unchanged and never uses the network.
const (
	fakeProgram = "#!/bin/sh\necho qwe v9.9.9\n"
	fakeCurl    = `#!/bin/sh
while [ $# -gt 1 ]; do
  [ "$1" = -o ] && out=$2
  shift
done
exec cp "$RELEASE/${1##*/}" "$out"
`
	fakeUname = `#!/bin/sh
case $1 in -s) echo "$SYSTEM" ;; -m) echo "$MACHINE" ;; esac
`
)

func TestInstallScript(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		system, machine string
		program         string
		checksum        string
		onPath          bool
		stderr          string
	}{
		"linux":           {system: "Linux", machine: "x86_64", program: fakeProgram},
		"linux arm":       {system: "Linux", machine: "aarch64", program: fakeProgram},
		"mac":             {system: "Darwin", machine: "arm64", program: fakeProgram, onPath: true},
		"other system":    {system: "FreeBSD", machine: "amd64", program: fakeProgram, stderr: "macOS and Linux only"},
		"other processor": {system: "Linux", machine: "riscv64", program: fakeProgram, stderr: "no build for riscv64"},
		"bad checksum":    {system: "Linux", machine: "x86_64", program: fakeProgram, checksum: strings.Repeat("0", 64), stderr: "checksum"},
		"does not run":    {system: "Linux", machine: "x86_64", program: "#!/bin/sh\nexit 1\n", stderr: "does not run"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[test.machine]
			if arch == "" {
				arch = test.machine
			}
			file := "qwe_" + strings.ToLower(test.system) + "_" + arch + ".tar.gz"
			release := releaseFile(t, test.program)
			sum := test.checksum
			if sum == "" {
				sum = fmt.Sprintf("%x", sha256.Sum256(release))
			}
			s.write(map[string]string{
				"release/" + file:        string(release),
				"release/checksums.txt":  sum + "  " + file + "\n",
				"fake/curl":              fakeCurl,
				"fake/uname":             fakeUname,
				".local/bin/qwe":         "old",
				".local/bin/another-one": "kept",
			})
			if err := errors.Join(os.Chmod(s.path("fake/curl"), 0o755), os.Chmod(s.path("fake/uname"), 0o755)); err != nil {
				t.Fatal(err)
			}
			path := s.path("fake") + ":" + os.Getenv("PATH")
			if test.onPath {
				path += ":" + s.path(".local/bin")
			}

			script, err := os.Open("install.sh")
			if err != nil {
				t.Fatal(err)
			}
			defer script.Close()
			cmd := exec.CommandContext(t.Context(), "sh")
			cmd.Dir, cmd.Stdin = s.home, script
			// Containers and cron do not set SHELL.
			s.env = slices.DeleteFunc(s.env, func(v string) bool { return strings.HasPrefix(v, "SHELL=") })
			s.env = append(s.env, "PATH="+path, "RELEASE="+s.path("release"), "SYSTEM="+test.system, "MACHINE="+test.machine)
			cmd.Env = s.env
			out := s.finish(cmd)

			want, code := test.program, 0
			if test.stderr != "" {
				want, code = "old", 1
			}
			if out.code != code || !strings.Contains(out.stderr, test.stderr) {
				t.Fatalf("install = %+v", out)
			}
			if got, err := os.ReadFile(s.path(".local/bin/qwe")); err != nil || string(got) != want {
				t.Errorf("the program is %q, %v", got, err)
			}
			if code == 0 && (!strings.Contains(out.stdout, "Installed qwe v9.9.9") || strings.Contains(out.stdout, "not in your PATH") == test.onPath) {
				t.Errorf("stdout = %s", out.stdout)
			}
			if left, _ := filepath.Glob(s.path(".local/bin/.qwe-install-*")); len(left) > 0 {
				t.Errorf("left behind %q", left)
			}
		})
	}
}

func releaseFile(t *testing.T, program string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	err := tw.WriteHeader(&tar.Header{Name: "qwe", Mode: 0o755, Size: int64(len(program))})
	_, werr := tw.Write([]byte(program))
	if err := errors.Join(err, werr, tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

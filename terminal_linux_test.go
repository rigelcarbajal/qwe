package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// terminal runs qwe in a pseudo-terminal, which Linux can open without a
// dependency. It types each key after its text shows up.
func terminal(t *testing.T, cmd *exec.Cmd, columns uint16, steps ...[2]string) string {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("needs /dev/ptmx")
	}
	defer ptmx.Close()
	ioctl := func(request uintptr, arg unsafe.Pointer) {
		t.Helper()
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), request, uintptr(arg)); errno != 0 {
			t.Fatal(errno)
		}
	}
	var unlock, number int32
	size := [4]uint16{24, columns}
	ioctl(syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	ioctl(syscall.TIOCGPTN, unsafe.Pointer(&number))
	ioctl(syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin, cmd.Stderr = tty, tty
	if cmd.Stdout == nil {
		cmd.Stdout = tty
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := tty.Close(); err != nil {
		t.Fatal(err)
	}
	chunks := make(chan string)
	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if err != nil {
				return
			}
			chunks <- string(buf[:n])
		}
	}()
	var all, unseen string
	deadline := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case chunk, ok := <-chunks:
			open = ok
			all, unseen = all+chunk, unseen+chunk
		case <-deadline:
			_ = cmd.Process.Kill()
			t.Fatalf("timed out waiting for %q in %q", steps, all)
		}
		if len(steps) > 0 && strings.Contains(unseen, steps[0][0]) {
			if _, err := ptmx.WriteString(steps[0][1]); err != nil {
				t.Fatal(err)
			}
			unseen, steps = "", steps[1:]
		}
	}
	_ = cmd.Wait()
	if len(steps) > 0 {
		t.Errorf("never saw %q in %q", steps[0][0], all)
	}
	return all
}

func terminalSandbox(t *testing.T) *sandbox {
	t.Helper()
	s := newSandbox(t)
	s.env = append(s.env, "TERM=xterm")
	s.ok("space", "add", "work")
	for _, name := range []string{"api", "billing", "mobile"} {
		s.ok("new", name)
	}
	return s
}

func TestPicker(t *testing.T) {
	t.Parallel()
	const ready = "\x1b[8C" // The cursor after an empty filter.
	tests := []struct {
		name  string
		steps [][2]string
		want  string
	}{
		{"filter", [][2]string{{ready, "bil"}, {"filter: bil", "\r"}}, "work/billing"},
		{"typed at once", [][2]string{{ready, "mob\r"}}, "work/mobile"},
		{"arrows", [][2]string{{ready, "\x1b[B"}, {"> 2", "\x1b[B"}, {"> 3", "\x1b[A"}, {"> 2", "\r"}}, "work/billing"},
		{"erase", [][2]string{{ready, "zz"}, {"no matches", "\x7f"}, {"filter: z", "\x7f"}, {"> 1", "\r"}}, "work/api"},
		{"escape", [][2]string{{ready, "\x1b"}}, ""},
		{"ctrl+c", [][2]string{{ready, "\x03"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := terminalSandbox(t)
			out, err := os.Create(s.path("stdout"))
			if err != nil {
				t.Fatal(err)
			}
			cmd := s.command("go")
			cmd.Stdout = out
			screen := terminal(t, cmd, 80, tt.steps...)
			got, err := os.ReadFile(out.Name())
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if tt.want != "" {
				want = s.path(tt.want) + "\n"
			}
			if string(got) != want || cmd.ProcessState.ExitCode() != 0 {
				t.Errorf("stdout = %q, want %q\nscreen: %q", got, want, screen)
			}
		})
	}
}

func TestPrompts(t *testing.T) {
	t.Parallel()
	s := terminalSandbox(t)
	s.ok("archive", "api")
	s.ok("archive", "billing")
	terminal(t, s.command("rm", "api"), 80, [2]string{"confirm:", "wrong\n"})
	s.wantProjects(map[int]string{1: "work/api archived", 2: "work/billing archived", 3: "work/mobile active"})
	terminal(t, s.command("rm", "api"), 80, [2]string{"cannot be undone.", "api\n"})
	cmd := s.command("rm", "billing")
	if out := terminal(t, cmd, 80, [2]string{"confirm:", "\x03"}); !strings.Contains(out, "canceled") {
		t.Errorf("ctrl+c at a prompt = %q", out)
	}
	s.wantProjects(map[int]string{2: "work/billing archived", 3: "work/mobile active"})

	fresh := newSandbox(t)
	terminal(t, fresh.command("setup"), 80, [2]string{"projects]:", "~/code\n"})
	if l := fresh.list(); len(l.Spaces) != 1 || l.Spaces[0].Path != fresh.path("code") {
		t.Errorf("spaces = %+v", l.Spaces)
	}
}

func TestScreens(t *testing.T) {
	t.Parallel()
	s := terminalSandbox(t)
	s.ok("new", "設計")
	wide := terminal(t, s.command("ls", "-l"), 80)
	if !strings.Contains(wide, "~/work") || strings.Count(wide, "20") != 8 || !strings.Contains(wide, "\x1b[32m   1\x1b[0m") {
		t.Errorf("80 columns = %q", wide)
	}
	narrow := terminal(t, s.command("ls", "-l", "--no-color"), 40)
	if strings.Count(narrow, "20") != 4 || strings.Contains(narrow, "\x1b") {
		t.Errorf("40 columns = %q", narrow)
	}
	s.env = append(s.env, "NO_COLOR=1")
	if out := terminal(t, s.command(), 80); !strings.Contains(out, `\__, |\_/\_/\___| _`) || strings.Contains(out, "\x1b") {
		t.Errorf("home = %q", out)
	}
	if out := terminal(t, s.command(), 30); strings.Contains(out, `\__,`) {
		t.Errorf("narrow home = %q", out)
	}
}

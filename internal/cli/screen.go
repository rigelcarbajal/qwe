package cli

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// screen is an output stream and what it can show.
type screen struct {
	file  *os.File
	tty   bool
	color bool
	// width is 0 when the output is not a terminal and must not be shortened.
	width int
	home  string
}

func newScreen(f *os.File, getenv func(string) string) *screen {
	s := &screen{file: f}
	s.width, s.tty = terminalWidth(f)
	s.color = s.tty && getenv("NO_COLOR") == "" && getenv("TERM") != "dumb"
	return s
}

// terminalWidth reports the columns of a terminal, and whether f is one.
func terminalWidth(f *os.File) (int, bool) {
	var size struct{ rows, cols, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ,
		uintptr(unsafe.Pointer(&size))) //nolint:gosec // The only way to ask without a dependency.
	if errno != 0 {
		return 0, false
	}
	if size.cols == 0 {
		return 80, true
	}
	return int(size.cols), true
}

// line prints one line. A failed write to a terminal or closed pipe has nowhere
// to be reported.
func (s *screen) line(format string, args ...any) {
	_, _ = fmt.Fprintf(s.file, format+"\n", args...)
}

func (s *screen) style(code, text string) string {
	if !s.color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s *screen) bold(text string) string   { return s.style("1", text) }
func (s *screen) dim(text string) string    { return s.style("2", text) }
func (s *screen) red(text string) string    { return s.style("31", text) }
func (s *screen) green(text string) string  { return s.style("32", text) }
func (s *screen) yellow(text string) string { return s.style("33", text) }

// path shortens the home folder to ~ for people and keeps it when piped.
func (s *screen) path(path string) string {
	if s.tty {
		if path == s.home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(path, s.home+"/"); ok {
			path = "~/" + rest
		}
	}
	return clean(path)
}

// clean replaces control characters: names come from the disk and could
// otherwise send commands to the terminal.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return '?'
		}
		return r
	}, text)
}

// shorten cuts text to a display width, ending in "...".
func shorten(text string, width int) string {
	if displayWidth(text) <= width {
		return text
	}
	for text != "" && displayWidth(text)+3 > width {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return text + "..."
}

func padRight(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-displayWidth(text)))
}

func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(0, width-displayWidth(text))) + text
}

// displayWidth counts terminal columns, not bytes.
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		case wide(r):
			width += 2
		default:
			width++
		}
	}
	return width
}

// wide reports characters that take two columns, mostly East Asian and emoji.
func wide(r rune) bool {
	return r >= 0x1100 && r <= 0x115f ||
		r >= 0x2e80 && r <= 0x303e ||
		r >= 0x3041 && r <= 0xa4cf ||
		r >= 0xac00 && r <= 0xd7a3 ||
		r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe30 && r <= 0xfe6f ||
		r >= 0xff00 && r <= 0xff60 ||
		r >= 0xffe0 && r <= 0xffe6 ||
		r >= 0x1f300 && r <= 0x1f64f ||
		r >= 0x1f680 && r <= 0x1f6ff ||
		r >= 0x1f900 && r <= 0x1f9ff ||
		r >= 0x20000 && r <= 0x3fffd
}

func formatSize(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value, unit := float64(bytes), 0
	for value >= 999.5 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	if unit > 0 && value < 9.95 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + " " + units[unit]
	}
	return fmt.Sprintf("%.0f %s", value, units[unit])
}

func formatDate(t time.Time) string { return t.Local().Format("2006-01-02") }

// count joins a number and a noun: "1 project", "2 projects".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// showProgress makes long operations report on one line of stderr. The function
// it returns clears that line.
func (a *app) showProgress(verb string) (done func()) {
	if !a.err.tty {
		return func() {}
	}
	start, last := time.Now(), -1
	a.ws.Progress = func(name string, done, total int64) {
		if total <= 0 || time.Since(start) < time.Second {
			return
		}
		if percent := int(min(done*100/total, 100)); percent != last {
			last = percent
			text := fmt.Sprintf("%s %s  %d%%", verb, clean(name), percent)
			_, _ = fmt.Fprint(a.err.file, "\r\x1b[K"+shorten(text, a.err.width-1))
		}
	}
	return func() {
		if last >= 0 {
			_, _ = fmt.Fprint(a.err.file, "\r\x1b[K")
		}
	}
}

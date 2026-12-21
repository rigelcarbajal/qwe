package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

const pickerRows = 10

// picker is the searchable list of "qwe go".
type picker struct {
	screen   *screen
	projects []workspace.Project
	filter   string
	selected int
}

type action int

const (
	stay action = iota
	choose
	cancel
)

// pick lets the user choose a project and returns its path, or "" if canceled.
func (a *app) pick(ctx context.Context, projects []workspace.Project) (path string, err error) {
	restore, err := rawMode(ctx, a.Stdin)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, restore()) }()

	p := &picker{screen: a.err, projects: projects}
	defer p.erase()
	keys := readKeys(ctx, a.Stdin)
	for {
		p.draw()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case key, ok := <-keys:
			if !ok {
				return "", nil
			}
			switch p.press(key) {
			case choose:
				return p.matches()[p.selected].Path, nil
			case cancel:
				return "", nil
			case stay:
			}
		}
	}
}

// rawMode makes the terminal deliver every key at once. stty is part of every
// macOS and Linux, and hides the differences between them.
func rawMode(ctx context.Context, tty *os.File) (restore func() error, err error) {
	stty := func(ctx context.Context, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "stty", args...) //nolint:gosec // Fixed arguments, or stty's own output.
		cmd.Stdin = tty
		out, err := cmd.Output()
		if err != nil {
			err = fmt.Errorf("stty: %w", err)
		}
		return strings.TrimSpace(string(out)), err
	}
	saved, err := stty(ctx, "-g")
	if err != nil {
		return nil, err
	}
	if _, err := stty(ctx, "-icanon", "-echo", "-isig", "min", "1", "time", "0"); err != nil {
		return nil, err
	}
	return func() error {
		// Even after a cancellation the terminal must go back to normal.
		_, err := stty(context.WithoutCancel(ctx), saved)
		return err
	}, nil
}

// readKeys sends what the user types. A blocked read cannot be stopped: it ends
// with the program, which exits right after the picker.
func readKeys(ctx context.Context, tty *os.File) <-chan string {
	keys := make(chan string)
	go func() {
		defer close(keys)
		buf := make([]byte, 256)
		for {
			n, err := tty.Read(buf)
			if err != nil {
				return
			}
			select {
			case keys <- string(buf[:n]):
			case <-ctx.Done():
				return
			}
		}
	}()
	return keys
}

// press handles one read from the terminal: a key, or pasted text.
func (p *picker) press(key string) action {
	switch key {
	case "\r", "\n":
		if len(p.matches()) > 0 {
			return choose
		}
		return stay
	case "\x1b", "\x03", "\x04":
		return cancel
	case "\x1b[A", "\x1bOA", "\x10":
		p.selected = max(p.selected-1, 0)
		return stay
	case "\x1b[B", "\x1bOB", "\x0e":
		p.selected = min(p.selected+1, max(len(p.matches())-1, 0))
		return stay
	case "\x7f", "\b":
		_, size := utf8.DecodeLastRuneInString(p.filter)
		p.filter = p.filter[:len(p.filter)-size]
		p.selected = 0
		return stay
	}
	if strings.HasPrefix(key, "\x1b") {
		return stay
	}
	// Fast typing can deliver several keys at once, Enter included.
	text, enter := key, false
	if i := strings.IndexAny(key, "\r\n"); i >= 0 {
		text, enter = key[:i], true
	}
	p.filter += strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text)
	p.selected = 0
	if enter && len(p.matches()) > 0 {
		return choose
	}
	return stay
}

func (p *picker) matches() []workspace.Project {
	filter := strings.ToLower(p.filter)
	var found []workspace.Project
	for _, project := range p.projects {
		text := fmt.Sprintf("%d %s %s/%s", project.Number, project.Name, project.Space, project.Name)
		if strings.Contains(strings.ToLower(text), filter) {
			found = append(found, project)
		}
	}
	return found
}

func (p *picker) draw() {
	found := p.matches()
	first := max(0, p.selected-pickerRows+1)
	last := min(first+pickerRows, len(found))
	numbers, names := 1, 0
	for _, project := range found[first:last] {
		numbers = max(numbers, len(fmt.Sprint(project.Number)))
		names = max(names, displayWidth(clean(project.Name)))
	}
	lines := make([]string, 0, pickerRows+3)
	for i, project := range found[first:last] {
		row := padLeft(fmt.Sprint(project.Number), numbers) + "  " + clean(project.Name)
		if used := 2 + numbers + 2 + names; used+2+displayWidth(project.Space) < p.screen.width {
			row = padRight(row, used-2) + "  " + clean(project.Space)
		}
		if first+i == p.selected {
			lines = append(lines, p.screen.green("> "+row))
		} else {
			lines = append(lines, "  "+row)
		}
	}
	if len(found) == 0 {
		lines = append(lines, "  no matches")
	}
	lines = append(lines, "", p.screen.dim("enter open   esc cancel"))

	p.erase()
	// Without automatic wrapping, a long name cannot break the line count.
	frame := "\x1b[?7lfilter: " + p.filter + "\r\n" + strings.Join(lines, "\r\n") + "\x1b[?7h"
	// Leave the cursor at the end of the filter.
	frame += fmt.Sprintf("\x1b[%dA\r\x1b[%dC", len(lines), len("filter: ")+displayWidth(p.filter))
	_, _ = fmt.Fprint(p.screen.file, frame)
}

// erase clears the last frame. The cursor is always on its first line.
func (p *picker) erase() {
	_, _ = fmt.Fprint(p.screen.file, "\r\x1b[J")
}

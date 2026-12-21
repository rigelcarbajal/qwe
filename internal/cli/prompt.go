package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// interactive reports whether there is someone to answer a question.
func (a *app) interactive() bool {
	_, tty := terminalWidth(a.Stdin)
	return tty && a.err.tty
}

// ask prints a question and returns the answer without spaces around it.
func (a *app) ask(ctx context.Context, question string) (string, error) {
	_, _ = fmt.Fprint(a.err.file, question+" ")
	type answer struct {
		text string
		err  error
	}
	// Reading cannot be interrupted, so wait for it or for Ctrl+C. The program
	// ends right after a cancellation, and the read with it.
	answers := make(chan answer, 1)
	go func() {
		text, err := bufio.NewReader(a.Stdin).ReadString('\n')
		answers <- answer{text, err}
	}()
	select {
	case <-ctx.Done():
		a.err.line("")
		return "", ctx.Err()
	case got := <-answers:
		if got.err != nil && !errors.Is(got.err, io.EOF) {
			return "", got.err
		}
		return strings.TrimSpace(got.text), nil
	}
}

// confirm asks a yes or no question. The default is no.
func (a *app) confirm(ctx context.Context, question string) (bool, error) {
	if a.yes {
		return true, nil
	}
	if !a.interactive() {
		return false, needsYes()
	}
	answer, err := a.ask(ctx, question+" [y/N]")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), err
}

func needsYes() error {
	return usage("Check it first with --dry-run, then repeat with --yes", "this needs confirmation, and there is no terminal to ask in")
}

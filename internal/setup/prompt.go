package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ErrInputClosed means stdin ended before the wizard finished.
var ErrInputClosed = errors.New("input ended before setup finished (use --yes for non-interactive setup)")

// Prompter asks line-based questions. It is deliberately simple (no raw
// terminal mode) so it behaves the same everywhere and is easy to script in tests.
type Prompter struct {
	in  *bufio.Reader
	out io.Writer
	eof bool
}

func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{in: bufio.NewReader(in), out: out}
}

// EOF reports whether input ran out while asking a question.
func (p *Prompter) EOF() bool { return p.eof }

func (p *Prompter) readLine() (string, bool) {
	line, err := p.in.ReadString('\n')
	if err != nil && line == "" {
		p.eof = true
		return "", false
	}
	return strings.TrimSpace(line), true
}

// Option is one choice in a Select.
type Option struct {
	Label string
	Hint  string
}

// Select shows numbered options and returns the chosen index (default def).
func (p *Prompter) Select(question string, opts []Option, def int) int {
	fmt.Fprintf(p.out, "\n? %s\n", question)
	for i, o := range opts {
		hint := ""
		if o.Hint != "" {
			hint = " - " + o.Hint
		}
		fmt.Fprintf(p.out, "  %d) %s%s\n", i+1, o.Label, hint)
	}
	for {
		fmt.Fprintf(p.out, "Choose [%d]: ", def+1)
		line, ok := p.readLine()
		if !ok {
			return def
		}
		if line == "" {
			return def
		}
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(opts) {
			return n - 1
		}
		fmt.Fprintf(p.out, "  Please enter a number from 1 to %d.\n", len(opts))
	}
}

// Input asks for a free-form value; empty input keeps def.
func (p *Prompter) Input(question, def string) string {
	fmt.Fprintf(p.out, "? %s [%s]: ", question, def)
	line, ok := p.readLine()
	if !ok || line == "" {
		return def
	}
	return line
}

// Confirm asks a yes/no question.
func (p *Prompter) Confirm(question string, def bool) bool {
	hint := "Y/n"
	if !def {
		hint = "y/N"
	}
	for {
		fmt.Fprintf(p.out, "? %s [%s]: ", question, hint)
		line, ok := p.readLine()
		if !ok || line == "" {
			return def
		}
		switch strings.ToLower(line) {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
		fmt.Fprintln(p.out, "  Please answer y or n.")
	}
}

// Item is one row in a MultiSelect.
type Item struct {
	Label  string
	Hint   string
	On     bool
	Locked bool
}

// MultiSelect shows a checklist. Numbers toggle items, "a" selects all, "n"
// clears all unlocked items, and an empty line accepts. Returns the final state.
func (p *Prompter) MultiSelect(question string, items []Item) []bool {
	state := make([]bool, len(items))
	for i, it := range items {
		state[i] = it.On || it.Locked
	}
	for {
		fmt.Fprintf(p.out, "\n? %s\n", question)
		for i, it := range items {
			mark := "[ ]"
			if state[i] {
				mark = "[x]"
			}
			note := ""
			if it.Locked {
				note = " (always on)"
			}
			fmt.Fprintf(p.out, "  %s %2d. %s%s\n", mark, i+1, it.Label, note)
			if it.Hint != "" {
				fmt.Fprintf(p.out, "          %s\n", it.Hint)
			}
		}
		fmt.Fprint(p.out, "Toggle numbers (e.g. 2,4), a=all, n=none, Enter=accept: ")
		line, ok := p.readLine()
		if !ok || line == "" {
			return state
		}
		switch strings.ToLower(line) {
		case "a":
			for i := range state {
				state[i] = true
			}
			continue
		case "n":
			for i, it := range items {
				state[i] = it.Locked
			}
			continue
		}
		bad := false
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' }) {
			n, err := strconv.Atoi(tok)
			if err != nil || n < 1 || n > len(items) {
				fmt.Fprintf(p.out, "  Ignoring %q (expected 1-%d).\n", tok, len(items))
				bad = true
				continue
			}
			if items[n-1].Locked {
				fmt.Fprintf(p.out, "  %s is always on.\n", items[n-1].Label)
				continue
			}
			state[n-1] = !state[n-1]
		}
		_ = bad
	}
}

package ui

import (
	"fmt"
	"os"

	"atomicgo.dev/keyboard/keys"
	"github.com/pterm/pterm"
)

// TerminalPrompter is the real implementation of Prompter using pterm.
type TerminalPrompter struct{}

func NewTerminalPrompter() *TerminalPrompter {
	return &TerminalPrompter{}
}

func requireInteractiveTTY() error {
	info, err := os.Stdin.Stat()
	if err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		return fmt.Errorf("interactive prompt requires a terminal (stdin is not a TTY); pass explicit flags instead")
	}
	return nil
}

func (t *TerminalPrompter) Select(prompt string, options []string) (string, error) {
	if err := requireInteractiveTTY(); err != nil {
		return "", err
	}
	return pterm.DefaultInteractiveSelect.
		WithOptions(options).
		WithMaxHeight(15).
		WithDefaultText(prompt).
		Show()
}

func (t *TerminalPrompter) MultiSelect(prompt string, options []string) ([]string, error) {
	if err := requireInteractiveTTY(); err != nil {
		return nil, err
	}
	return pterm.DefaultInteractiveMultiselect.
		WithOptions(options).
		WithMaxHeight(15).
		WithCheckmark(&pterm.Checkmark{Checked: pterm.Green("✓"), Unchecked: " "}).
		WithDefaultText(prompt).
		WithFilter(false).
		WithKeySelect(keys.Space).
		WithKeyConfirm(keys.Enter).
		Show()
}

func (t *TerminalPrompter) InteractiveConfirm(prompt string, printer pterm.InteractiveConfirmPrinter) (bool, error) {
	if err := requireInteractiveTTY(); err != nil {
		return false, err
	}
	return printer.WithDefaultText(prompt).Show()
}

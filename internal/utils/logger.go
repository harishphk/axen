package utils

import (
	"os"

	"github.com/pterm/pterm"
)

func Success(msg string, args ...any) {
	pterm.Success.Printf(msg+"\n", args...)
}

func Info(msg string, args ...any) {
	pterm.Info.Printf(msg+"\n", args...)
}

func Warn(msg string, args ...any) {
	pterm.Warning.Printf(msg+"\n", args...)
}

func Error(msg string, args ...any) {
	errPrinter := pterm.Error.WithWriter(os.Stderr)
	info, err := os.Stderr.Stat()
	if os.Getenv("NO_COLOR") != "" || err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		errPrinter = errPrinter.WithMessageStyle(pterm.NewStyle()).WithPrefix(pterm.Prefix{Text: " ERROR ", Style: pterm.NewStyle()})
	}
	errPrinter.Printf(msg+"\n", args...)
}

func Debug(msg string, args ...any) {
	pterm.Debug.Printf(msg+"\n", args...)
}

var StartSpinner = func(text string) (*pterm.SpinnerPrinter, error) {
	return pterm.DefaultSpinner.Start(text)
}

func init() {
	// Override the default blocky spinner with a modern dots spinner
	pterm.DefaultSpinner.Sequence = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
}

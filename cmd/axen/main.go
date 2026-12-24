package main

import (
	"context"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/harishphk/axen/internal/cli"
	"github.com/pterm/pterm"
)

func isTTY(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func hasNoColorFlag(args []string) bool {
	return slices.Contains(args, "--no-color")
}

func main() {
	noColor := os.Getenv("NO_COLOR") != "" || hasNoColorFlag(os.Args[1:])
	if !noColor && isTTY(os.Stdout) {
		pterm.EnableColor()
	} else {
		pterm.DisableColor()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps := cli.NewDependencies()
	rootCmd := cli.NewRootCmd(deps)

	if err := rootCmd.ExecuteContext(ctx); err != nil {
		errPrinter := pterm.Error.WithWriter(os.Stderr)
		if noColor || !isTTY(os.Stderr) {
			errPrinter = errPrinter.WithMessageStyle(pterm.NewStyle()).WithPrefix(pterm.Prefix{Text: " ERROR ", Style: pterm.NewStyle()})
		}
		errPrinter.Println(err.Error())
		os.Exit(1)
	}
}

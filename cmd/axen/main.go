package main

import (
	"context"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/harishphk/axen/internal/cli"
	"github.com/harishphk/axen/internal/utils"
	"github.com/pterm/pterm"
)

func hasNoColorFlag(args []string) bool {
	return slices.Contains(args, "--no-color")
}

func main() {
	noColor := os.Getenv("NO_COLOR") != "" || hasNoColorFlag(os.Args[1:])
	if !noColor && utils.IsTerminal(os.Stdout) {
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
		if noColor || !utils.IsTerminal(os.Stderr) {
			errPrinter = errPrinter.WithMessageStyle(pterm.NewStyle()).WithPrefix(pterm.Prefix{Text: " ERROR ", Style: pterm.NewStyle()})
		}
		errPrinter.Println(err.Error())
		os.Exit(1)
	}
}

// Command lumilio-server is the server's process entry point: flags, the
// `config` subcommands, signal handling and the exit code. Everything else is
// internal/app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"lumilio.dev/server/internal/app"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/native/hostfs"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run is main without the exit: 0 after a clean shutdown, 1 when the server
// cannot start or fails, 2 for a bad command line (legacy: server/cmd/main.go).
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "config" {
		if err := config.RunCLI(args[1:], stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	configPath, err := parseCLI(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		_, _ = fmt.Fprint(stderr, app.DescribeStartupFailure(fmt.Errorf("load server configuration: %w", err)))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), hostfs.TerminationSignals()...)
	defer stop()
	if err := app.Run(ctx, cfg, app.Options{Console: stdout}); err != nil {
		// The server owns the classification and the operator guidance; this
		// host only prints it.
		_, _ = fmt.Fprint(stderr, app.DescribeStartupFailure(err))
		return 1
	}
	return 0
}

// parseCLI reads the one flag of the server. The old server's operator flags
// (pprof, the agent audit log and reference budgets) belong to units that do
// not exist yet and are refused as unknown flags until a unit owns them.
// TODO(port): the old break-glass environment switch is not carried over.
func parseCLI(args []string, stderr io.Writer) (string, error) {
	flags := flag.NewFlagSet("lumilio-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to the complete runtime TOML manifest (required)")
	flags.Usage = func() { _, _ = fmt.Fprintln(stderr, "usage: lumilio-server --config <path>") }
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if strings.TrimSpace(*configPath) == "" {
		flags.Usage()
		return "", errors.New("missing required --config <path>")
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return "", errors.New("unexpected positional arguments")
	}
	return strings.TrimSpace(*configPath), nil
}

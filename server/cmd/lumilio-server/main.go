// Command lumilio-server is the server's process entry point: flags, the
// `config` subcommands, signal handling and the exit code. Everything else is
// internal/app.
package main

import (
	"bufio"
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

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// run is main without the exit: 0 after a clean shutdown, 1 when the server
// cannot start or fails, 2 for a bad command line (legacy: server/cmd/main.go).
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "config" {
		if err := config.RunCLI(args[1:], stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	opts, err := parseCLI(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		_, _ = fmt.Fprint(stderr, app.DescribeStartupFailure(fmt.Errorf("load server configuration: %w", err)))
		return 1
	}
	// The token comes before the signals: until the host has sent it, a signal
	// ends the process as it ends any other.
	in := bufio.NewReader(stdin)
	hostToken := ""
	if opts.hostTokenStdin {
		if hostToken, err = readHostToken(in); err != nil {
			_, _ = fmt.Fprint(stderr, app.DescribeStartupFailure(fmt.Errorf("read the host's token: %w", err)))
			return 1
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), hostfs.TerminationSignals()...)
	defer stop()
	if opts.exitOnStdinClose {
		var cancel context.CancelFunc
		ctx, cancel = untilClosed(ctx, in)
		defer cancel()
	}
	if err := app.Run(ctx, cfg, app.Options{Console: stdout, HostToken: hostToken, ExternalMDNS: opts.externalMDNS}); err != nil {
		// The server owns the classification and the operator guidance; this
		// host only prints it.
		_, _ = fmt.Fprint(stderr, app.DescribeStartupFailure(err))
		return 1
	}
	return 0
}

// The bounds of a host's token.
const (
	minHostToken = 32
	maxHostToken = 512
)

// readHostToken reads the first line of r, the token of the process that
// started the server: 32 to 512 visible ASCII characters.
func readHostToken(r *bufio.Reader) (string, error) {
	var token []byte
	for {
		c, err := r.ReadByte()
		switch {
		case err != nil:
			return "", fmt.Errorf("standard input ended before the end of its first line: %w", err)
		case c == '\n':
			if len(token) < minHostToken {
				return "", fmt.Errorf("it is shorter than %d characters", minHostToken)
			}
			return string(token), nil
		case c <= ' ' || c > '~':
			return "", errors.New("it holds a character other than visible ASCII")
		case len(token) == maxHostToken:
			return "", fmt.Errorf("it is longer than %d characters", maxHostToken)
		}
		token = append(token, c)
	}
}

// untilClosed returns a context that also ends when r does. A parent process
// holds the other end of the pipe, so its exit, clean or not, ends the read.
// The reading goroutine ends with r, or with the process.
func untilClosed(parent context.Context, r io.Reader) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		defer cancel()
		_, _ = io.Copy(io.Discard, r)
	}()
	return ctx, cancel
}

// cliOptions are the server's own flags.
type cliOptions struct {
	configPath       string
	exitOnStdinClose bool
	hostTokenStdin   bool
	externalMDNS     bool
}

// parseCLI reads the server's flags. The old server's operator flags
// (pprof, the agent audit log and reference budgets) belong to units that do
// not exist yet and are refused as unknown flags until a unit owns them.
// TODO(port): the old break-glass environment switch is not carried over.
func parseCLI(args []string, stderr io.Writer) (cliOptions, error) {
	flags := flag.NewFlagSet("lumilio-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to the complete runtime TOML manifest (required)")
	exitOnStdinClose := flags.Bool("exit-on-stdin-close", false, "shut down when stdin closes, so the server never outlives the process that started it")
	hostTokenStdin := flags.Bool("host-token-stdin", false, "read a token from the first line of stdin and serve the host interface (/internal/v1, this computer only) to whoever presents it")
	mdns := flags.String("mdns", "internal", "who does mDNS: internal (the server) or external (the process that gave the token, which reports what it finds on the host interface)")
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: lumilio-server --config <path> [--exit-on-stdin-close] [--host-token-stdin [--mdns=external]]")
	}
	if err := flags.Parse(args); err != nil {
		return cliOptions{}, err
	}
	if strings.TrimSpace(*configPath) == "" {
		flags.Usage()
		return cliOptions{}, errors.New("missing required --config <path>")
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return cliOptions{}, errors.New("unexpected positional arguments")
	}
	switch {
	case *mdns != "internal" && *mdns != "external":
		return cliOptions{}, fmt.Errorf("--mdns is %q; it must be internal or external", *mdns)
	case *mdns == "external" && !*hostTokenStdin:
		return cliOptions{}, errors.New("--mdns=external needs --host-token-stdin: nobody else could report what it finds")
	}
	return cliOptions{
		configPath: strings.TrimSpace(*configPath), exitOnStdinClose: *exitOnStdinClose,
		hostTokenStdin: *hostTokenStdin, externalMDNS: *mdns == "external",
	}, nil
}

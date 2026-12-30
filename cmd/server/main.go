package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Version metadata can be injected at build time via -ldflags.
var (
	version   = "0.1.0"
	commit    = "dev"
	buildDate = ""
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "tickgo-server: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return runServe(nil, stdout, stderr)
	}

	switch args[0] {
	case "help", "-h", "--help":
		printRootUsage(stdout)
		return nil
	case "version", "-v", "--version":
		printVersion(stdout)
		return nil
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "healthcheck":
		return runHealthcheck(args[1:], stdout, stderr)
	case "user":
		return runUserCommand(args[1:], stdin, stdout, stderr)
	case "create-user":
		return runUserCreate(args[1:], stdin, stdout, stderr)
	case "backup":
		return runBackup(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(args[0], "-") {
			return runServe(args, stdout, stderr)
		}
		return fmt.Errorf("unknown command %q (run 'tickgo-server --help' for usage)", args[0])
	}
}

func printVersion(w io.Writer) {
	if buildDate != "" {
		fmt.Fprintf(w, "tickgo-server %s (commit=%s, built=%s)\n", version, commit, buildDate)
		return
	}
	fmt.Fprintf(w, "tickgo-server %s (commit=%s)\n", version, commit)
}

func printRootUsage(w io.Writer) {
	fmt.Fprintf(w, `tickgo-server %s - Self-hosted offline-first sync server for TickGo

Usage:
  tickgo-server [serve] [flags]      Start the HTTP/WebSocket sync server (default)
  tickgo-server healthcheck [flags]  Probe /healthz using configured TICKGO_ADDR
  tickgo-server user <subcommand>    Manage accounts (create, list, reset-password, delete)
  tickgo-server backup [flags]       Write a consistent online SQLite backup (VACUUM INTO)
  tickgo-server version              Print build version information
  tickgo-server help                 Show this help message

Serve flags (override environment variables):
  --addr <host:port>                 Listen address (env: TICKGO_ADDR, default: 127.0.0.1:8080)
  --db <path>                        SQLite database path (env: TICKGO_DB_PATH, default: ./tickgo-server.db)
  --allow-registration[=bool]        Allow /api/v1/auth/register (env: TICKGO_ALLOW_REGISTRATION, default: true)
  --trust-proxy[=bool]               Trust forwarded headers from trusted proxies (env: TICKGO_TRUST_PROXY, default: false)
  --trusted-proxies <cidrs>          Optional comma-separated trusted proxy IPs/CIDRs (env: TICKGO_TRUSTED_PROXIES, default: loopback+private when --trust-proxy=true)
  --env-file <path>                  Optional KEY=VALUE file loaded as fallback defaults

Bootstrap & secret environment variables:
  TICKGO_ADMIN_EMAIL                 Optional first-boot account email (idempotent on restart)
  TICKGO_ADMIN_PASSWORD[_FILE]       Password for first-boot account (min 8 chars)
  TICKGO_JWT_SECRET[_FILE]           Optional >=32-byte JWT signing key (auto-generated in DB if omitted)

Run 'tickgo-server <command> --help' for command-specific flags.
`, version)
}

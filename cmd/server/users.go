package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/store"
)

func runUserCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printUserUsage(stdout)
		return nil
	}
	switch args[0] {
	case "create":
		return runUserCreate(args[1:], stdin, stdout, stderr)
	case "list":
		return runUserList(args[1:], stdout, stderr)
	case "reset-password":
		return runUserResetPassword(args[1:], stdin, stdout, stderr)
	case "delete":
		return runUserDelete(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown user subcommand %q (expected create, list, reset-password, or delete)", args[0])
	}
}

func printUserUsage(w io.Writer) {
	fmt.Fprint(w, `Manage TickGo sync server accounts

Usage:
  tickgo-server user create --email <addr> [--db <path>] [--password-stdin | --password-file <file> | --password <pw>]
  tickgo-server user list [--db <path>] [--json]
  tickgo-server user reset-password --email <addr> [--db <path>] [--password-stdin | --password-file <file> | --password <pw>]
  tickgo-server user delete --email <addr> --yes [--db <path>]

Password resolution order:
  CLI flag (--password-stdin | --password-file | --password) > TICKGO_USER_PASSWORD[_FILE]
`)
}

func runUserCreate(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	emailFlag := fs.String("email", "", "user email address")
	passwordFlag := fs.String("password", "", "user password (prefer --password-stdin, --password-file, or TICKGO_USER_PASSWORD)")
	passwordFile := fs.String("password-file", "", "read user password from file")
	passwordStdin := fs.Bool("password-stdin", false, "read user password from stdin")
	dbPathFlag := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "server SQLite database path")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	email, err := auth.NormalizeEmail(*emailFlag)
	if err != nil {
		return err
	}
	password, err := resolveUserPassword(*passwordFlag, *passwordFile, *passwordStdin, stdin, lookup)
	if err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, email, hash)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "created user %s (%s)\n", user.Email, user.ID)
	return nil
}

func runUserList(args []string, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("user list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPathFlag := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "server SQLite database path")
	jsonOut := fs.Bool("json", false, "output JSON")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if err := requireExistingDB(*dbPathFlag); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	users, err := st.ListUsers(ctx)
	if err != nil {
		return err
	}
	if *jsonOut {
		if users == nil {
			users = []store.UserSummary{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(users)
	}
	if len(users) == 0 {
		fmt.Fprintln(stdout, "no users found")
		return nil
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "EMAIL\tSESSIONS\tENTITIES\tCREATED (UTC)\tID")
	for _, u := range users {
		created := time.UnixMilli(u.CreatedAtMs).UTC().Format("2006-01-02 15:04:05")
		fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\n", u.Email, u.ActiveSessionCount, u.EntityCount, created, u.ID)
	}
	return tw.Flush()
}

func runUserResetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("user reset-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	emailFlag := fs.String("email", "", "user email address")
	passwordFlag := fs.String("password", "", "new password (prefer --password-stdin, --password-file, or TICKGO_USER_PASSWORD)")
	passwordFile := fs.String("password-file", "", "read new password from file")
	passwordStdin := fs.Bool("password-stdin", false, "read new password from stdin")
	dbPathFlag := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "server SQLite database path")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	email, err := auth.NormalizeEmail(*emailFlag)
	if err != nil {
		return err
	}
	password, err := resolveUserPassword(*passwordFlag, *passwordFile, *passwordStdin, stdin, lookup)
	if err != nil {
		return err
	}
	if err := requireExistingDB(*dbPathFlag); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, revoked, err := st.ResetUserPassword(ctx, email, hash)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "reset password for %s (%s); revoked %d active session(s)\n", user.Email, user.ID, revoked)
	return nil
}

func runUserDelete(args []string, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("user delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	emailFlag := fs.String("email", "", "user email address")
	confirmYes := fs.Bool("yes", false, "confirm permanent deletion of user and all synced data")
	dbPathFlag := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "server SQLite database path")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	email, err := auth.NormalizeEmail(*emailFlag)
	if err != nil {
		return err
	}
	if !*confirmYes {
		return errors.New("refusing to delete user without --yes (deletes account, sessions, and all synced data)")
	}
	if err := requireExistingDB(*dbPathFlag); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	user, err := st.DeleteUser(ctx, email)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "deleted user %s (%s)\n", user.Email, user.ID)
	return nil
}

func resolveUserPassword(direct, filePath string, fromStdin bool, stdin io.Reader, lookup envLookup) (string, error) {
	explicitSources := 0
	if direct != "" {
		explicitSources++
	}
	if filePath != "" {
		explicitSources++
	}
	if fromStdin {
		explicitSources++
	}
	if explicitSources > 1 {
		return "", errors.New("specify only one of --password, --password-file, or --password-stdin")
	}

	var password string
	switch {
	case direct != "":
		password = direct
	case filePath != "":
		v, err := readSecretValue("", filePath, "PASSWORD")
		if err != nil {
			return "", err
		}
		password = v
	case fromStdin:
		raw, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		password = strings.TrimRight(string(raw), "\r\n")
	default:
		v, err := readSecretValue(lookup("TICKGO_USER_PASSWORD"), strings.TrimSpace(lookup("TICKGO_USER_PASSWORD_FILE")), "TICKGO_USER_PASSWORD")
		if err != nil {
			return "", err
		}
		password = v
	}
	if err := auth.ValidatePassword(password); err != nil {
		return "", err
	}
	return password, nil
}

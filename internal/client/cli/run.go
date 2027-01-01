package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/futuretea/tickgo/internal/client/store"
)

// Version holds the CLI/MCP build version and can be overridden at link time via -ldflags -X.
var Version = "0.1.0"

const (
	maxBatchInputBytes = 4 << 20

	exitOK       = 0
	exitRuntime  = 1
	exitUsage    = 2
	exitConflict = 3
	exitNotFound = 4
)

// Env carries injected I/O streams and environment lookup for CLI execution and testing.
type Env struct {
	Stdin         io.Reader
	Stdout        io.Writer
	Stderr        io.Writer
	Getenv        func(string) string
	UserConfigDir string
}

// DefaultEnv returns an Env wired to standard process streams and os.Getenv.
func DefaultEnv() Env {
	return Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
	}
}

var globalValueFlags = map[string]bool{
	"--db":       true,
	"-db":        true,
	"--data-dir": true,
	"-data-dir":  true,
	"--tz":       true,
	"-tz":        true,
}

type globalOpts struct {
	dbFlag      string
	dataDirFlag string
	devFlag     bool
	initFlag    bool
	tzFlag      string
	jsonErr     *bool
}

type cliError struct {
	exitCode  int
	code      string
	message   string
	hint      string
	batchID   string
	conflicts []store.UndoConflictItem
}

func (e *cliError) Error() string { return e.message }

// Run executes the tickgo CLI with args and env and returns the process exit code.
func Run(ctx context.Context, args []string, env Env) int {
	g, subArgs, showHelp, showVersion, err := parseGlobalOpts(args)
	if err != nil {
		writeCLIError(env.Stderr, hasJSONFlag(args, globalValueFlags), &cliError{exitCode: exitUsage, code: "usage_error", message: err.Error(), hint: "Run `tickgo --help` for usage."})
		return exitUsage
	}
	if showHelp {
		printRootUsage(env.Stdout)
		return exitOK
	}
	if showVersion {
		_, _ = fmt.Fprintf(env.Stdout, "tickgo v%s\n", Version)
		return exitOK
	}
	if len(subArgs) == 0 || subArgs[0] == "help" {
		printRootUsage(env.Stdout)
		return exitOK
	}

	jsonErr := hasJSONFlag(subArgs[1:], globalValueFlags)
	g.jsonErr = &jsonErr
	cmdErr := dispatchCommand(ctx, g, subArgs, env)
	if cmdErr == nil || errors.Is(cmdErr, errHelpPrinted) {
		return exitOK
	}
	ce := classifyError(cmdErr)
	writeCLIError(env.Stderr, jsonErr, ce)
	return ce.exitCode
}

func parseGlobalOpts(args []string) (globalOpts, []string, bool, bool, error) {
	var g globalOpts
	showVersion := false
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			return g, args[i+1:], false, showVersion, nil
		}
		if a == "-h" || a == "--help" {
			return g, nil, true, false, nil
		}
		if a == "-v" || a == "--version" {
			showVersion = true
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") {
			return g, args[i:], false, showVersion, nil
		}
		consumed, err := applyGlobalFlag(&g, args[i:])
		if err != nil {
			return g, nil, false, false, err
		}
		i += consumed
	}
	return g, nil, false, showVersion, nil
}

func applyGlobalFlag(g *globalOpts, rest []string) (int, error) {
	flagName, inlineVal, hasInline := strings.Cut(rest[0], "=")
	nextVal := func() (string, int, error) {
		if hasInline {
			return inlineVal, 1, nil
		}
		if len(rest) < 2 {
			return "", 0, fmt.Errorf("flag %s requires a value", flagName)
		}
		return rest[1], 2, nil
	}
	switch flagName {
	case "--db", "-db":
		v, n, err := nextVal()
		g.dbFlag = v
		return n, err
	case "--data-dir", "-data-dir":
		v, n, err := nextVal()
		g.dataDirFlag = v
		return n, err
	case "--dev", "-dev":
		return parseGlobalBoolFlag(&g.devFlag, flagName, inlineVal, hasInline)
	case "--init", "-init":
		return parseGlobalBoolFlag(&g.initFlag, flagName, inlineVal, hasInline)
	case "--tz", "-tz":
		v, n, err := nextVal()
		g.tzFlag = v
		return n, err
	default:
		return 0, fmt.Errorf("unknown global flag %q", flagName)
	}
}

func parseGlobalBoolFlag(dst *bool, flagName, inlineVal string, hasInline bool) (int, error) {
	if !hasInline {
		*dst = true
		return 1, nil
	}
	v, err := strconv.ParseBool(inlineVal)
	if err != nil {
		return 0, fmt.Errorf("invalid boolean value %q for %s", inlineVal, flagName)
	}
	*dst = v
	return 1, nil
}

func bindGlobalFlags(fs *flag.FlagSet, g *globalOpts) {
	if g == nil {
		return
	}
	fs.StringVar(&g.dbFlag, "db", g.dbFlag, "explicit SQLite database path")
	fs.StringVar(&g.dataDirFlag, "data-dir", g.dataDirFlag, "TickGo data directory")
	fs.BoolVar(&g.devFlag, "dev", g.devFlag, "use dev database")
	fs.BoolVar(&g.initFlag, "init", g.initFlag, "allow creating a new production database when dev database exists")
	fs.StringVar(&g.tzFlag, "tz", g.tzFlag, "IANA timezone")
}

func consumeLeadingGlobalFlags(g *globalOpts, args []string) ([]string, bool, error) {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			return args[i:], false, nil
		}
		if a == "-h" || a == "--help" {
			return nil, true, nil
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return args[i:], false, nil
		}
		consumed, err := applyGlobalFlag(g, args[i:])
		if err != nil {
			return nil, false, &cliError{
				exitCode: exitUsage,
				code:     "usage_error",
				message:  err.Error(),
				hint:     "Pass global flags before or after subcommands (before '--').",
			}
		}
		i += consumed
	}
	return nil, false, nil
}

func parseSubcommandGroup(g *globalOpts, args []string, group, missingMsg, missingHint string, stdout io.Writer) (string, []string, error) {
	rest, showHelp, err := consumeLeadingGlobalFlags(g, args)
	if err != nil {
		return "", nil, err
	}
	if showHelp || (len(rest) > 0 && isHelpArg(rest[0])) {
		return "", nil, printSubcommandHelp(stdout, group)
	}
	if len(rest) == 0 {
		return "", nil, &cliError{exitCode: exitUsage, code: "usage_error", message: missingMsg, hint: missingHint}
	}
	return rest[0], rest[1:], nil
}

func resolveDB(g globalOpts, env Env) (ResolvedDBPath, error) {
	getenv := env.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	res, err := ResolveDBPath(DBPathOptions{
		DBFlag:        g.dbFlag,
		DataDirFlag:   g.dataDirFlag,
		DevFlag:       g.devFlag,
		EnvDB:         getenv("TICKGO_DB"),
		EnvDataDir:    getenv("TICKGO_DATA_DIR"),
		UserConfigDir: env.UserConfigDir,
	})
	if err != nil {
		return ResolvedDBPath{}, &cliError{exitCode: exitUsage, code: "invalid_db_flags", message: err.Error(), hint: "Pass only one of --db, --data-dir, or --dev."}
	}
	return res, nil
}

func openReadOnlyDB(ctx context.Context, g globalOpts, env Env) (*store.Store, ResolvedDBPath, error) {
	res, err := resolveDB(g, env)
	if err != nil {
		return nil, res, err
	}
	if !res.Exists {
		return nil, res, missingDBError(res)
	}
	st, err := store.OpenReadOnly(ctx, res.Path)
	if err != nil {
		return nil, res, err
	}
	return st, res, nil
}

func openExistingWritableDB(ctx context.Context, g globalOpts, env Env) (*store.Store, ResolvedDBPath, error) {
	res, err := resolveDB(g, env)
	if err != nil {
		return nil, res, err
	}
	if !res.Exists {
		return nil, res, missingDBError(res)
	}
	st, err := store.Open(ctx, res.Path)
	if err != nil {
		return nil, res, err
	}
	return st, res, nil
}

func openWritableDB(ctx context.Context, g globalOpts, env Env) (*store.Store, ResolvedDBPath, error) {
	res, err := resolveDB(g, env)
	if err != nil {
		return nil, res, err
	}
	if !res.Exists && res.DevDBExistsHint && !g.initFlag {
		return nil, res, &cliError{
			exitCode: exitUsage,
			code:     "dev_db_exists_hint",
			message:  fmt.Sprintf("production database not found at %s, while dev database exists at %s", res.Path, res.DevDBPath),
			hint:     "Pass --dev to use the dev database, --db <path> for an explicit path, or --init to create a new production database.",
		}
	}
	st, err := store.Open(ctx, res.Path)
	if err != nil {
		return nil, res, err
	}
	return st, res, nil
}

func missingDBError(res ResolvedDBPath) *cliError {
	hint := "Launch TickGo first or pass --db <path> / --data-dir <dir>."
	if res.DevDBExistsHint {
		hint = fmt.Sprintf("A dev database exists at %s. Re-run with --dev or pass --db <path>.", res.DevDBPath)
	}
	return &cliError{
		exitCode: exitNotFound,
		code:     "db_not_found",
		message:  fmt.Sprintf("database not found at %s", res.Path),
		hint:     hint,
	}
}

// reorderArgs moves flags (including trailing flags after positional args) before positional arguments
// while honoring "--" as end-of-flags, so Go's stdlib flag.FlagSet parses them predictably.
func reorderArgs(args []string, valueFlags map[string]bool) ([]string, error) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name, _, hasEq := strings.Cut(a, "=")
			if !hasEq && valueFlags[name] {
				if i+1 >= len(args) {
					return nil, &cliError{
						exitCode: exitUsage,
						code:     "usage_error",
						message:  fmt.Sprintf("flag needs an argument: %s", name),
					}
				}
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) > 0 {
		flags = append(flags, "--")
		flags = append(flags, pos...)
	}
	return flags, nil
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func collectValueFlags(fs *flag.FlagSet) map[string]bool {
	valueFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			return
		}
		valueFlags["-"+f.Name] = true
		valueFlags["--"+f.Name] = true
	})
	return valueFlags
}

func parseFlags(fs *flag.FlagSet, g *globalOpts, args []string, stdout io.Writer) error {
	bindGlobalFlags(fs, g)
	valueFlags := collectValueFlags(fs)
	if g != nil && g.jsonErr != nil {
		*g.jsonErr = fs.Lookup("json") != nil && hasJSONFlag(args, valueFlags)
	}
	reordered, err := reorderArgs(args, valueFlags)
	if err != nil {
		return err
	}
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return printSubcommandHelp(stdout, fs.Name())
		}
		return &cliError{exitCode: exitUsage, code: "usage_error", message: err.Error()}
	}
	return nil
}

func parseFlagsNoArgs(fs *flag.FlagSet, g *globalOpts, args []string, stdout io.Writer) error {
	if err := parseFlags(fs, g, args, stdout); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return &cliError{
			exitCode: exitUsage,
			code:     "usage_error",
			message:  fmt.Sprintf("%s accepts flags only, not positional arguments", fs.Name()),
		}
	}
	return nil
}

func hasJSONFlag(args []string, valueFlags map[string]bool) bool {
	asJSON := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		name, val, hasEq := strings.Cut(a, "=")
		if name == "-json" || name == "--json" {
			if !hasEq {
				asJSON = true
			} else if b, err := strconv.ParseBool(val); err == nil {
				asJSON = b
			}
			continue
		}
		if !hasEq && valueFlags[name] && i+1 < len(args) {
			i++
		}
	}
	return asJSON
}

func classifyError(err error) *cliError {
	var ce *cliError
	if errors.As(err, &ce) {
		return ce
	}
	var conflictErr *store.UndoConflictError
	if errors.As(err, &conflictErr) {
		return &cliError{
			exitCode:  exitConflict,
			code:      "undo_conflict",
			message:   conflictErr.Error(),
			hint:      "Review conflicting entities or re-run with --force to override.",
			batchID:   conflictErr.BatchID,
			conflicts: conflictErr.Conflicts,
		}
	}
	switch {
	case errors.Is(err, store.ErrUnsupportedActionOp):
		return &cliError{exitCode: exitUsage, code: "forbidden_action", message: err.Error(), hint: "Permanent deletion ops are forbidden; use non-destructive batch ops or `tickgo batch undo`."}
	case errors.Is(err, store.ErrActionValidation):
		return &cliError{exitCode: exitUsage, code: "validation_error", message: err.Error()}
	case errors.Is(err, store.ErrInvalidSnapshot):
		return &cliError{exitCode: exitUsage, code: "invalid_snapshot", message: err.Error()}
	case errors.Is(err, store.ErrBatchAlreadyUndone):
		return &cliError{exitCode: exitConflict, code: "already_undone", message: err.Error()}
	case errors.Is(err, store.ErrNoUndoableBatch), errors.Is(err, store.ErrBatchNotFound):
		return &cliError{exitCode: exitNotFound, code: "not_found", message: err.Error()}
	default:
		if strings.Contains(err.Error(), "not found") {
			return &cliError{exitCode: exitNotFound, code: "not_found", message: err.Error()}
		}
		return &cliError{exitCode: exitRuntime, code: "runtime_error", message: err.Error()}
	}
}

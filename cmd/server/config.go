package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/futuretea/tickgo/internal/server/api"
)

const (
	defaultAddr   = "127.0.0.1:8080"
	defaultDBPath = "./tickgo-server.db"
)

type serveConfig struct {
	Addr              string
	DBPath            string
	AllowRegistration bool
	TrustProxy        bool
	TrustedProxies    []string
	JWTSecret         string
	JWTSecretFile     string
	AdminEmail        string
	AdminPassword     string
	AdminPasswordFile string
}

type envLookup func(key string) string

func makeEnvLookup(fileEnv map[string]string) envLookup {
	return func(key string) string {
		if v, ok := os.LookupEnv(key); ok {
			return v
		}
		if fileEnv != nil {
			return fileEnv[key]
		}
		return ""
	}
}

func envOrDefault(lookup envLookup, key, fallback string) string {
	if v := strings.TrimSpace(lookup(key)); v != "" {
		return v
	}
	return fallback
}

func parseEnvBool(lookup envLookup, key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(lookup(key))
	if raw == "" {
		return fallback, nil
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q for %s (use true/false)", raw, key)
	}
}

func loadEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open env file %q: %w", path, err)
	}
	defer f.Close()

	values := make(map[string]string)
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("env file %q line %d: expected KEY=VALUE", path, lineNo)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("env file %q line %d: empty key", path, lineNo)
		}
		values[key] = unquoteEnvValue(strings.TrimSpace(val))
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read env file %q: %w", path, err)
	}
	return values, nil
}

func unquoteEnvValue(val string) string {
	if len(val) < 2 {
		return val
	}
	if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
		return val[1 : len(val)-1]
	}
	return val
}

// extractEnvFileFlag pre-scans args for --env-file so file values act as defaults under process env and CLI flags.
func extractEnvFileFlag(args []string) (string, error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--env-file" || arg == "-env-file" {
			if i+1 >= len(args) {
				return "", errors.New("--env-file requires a path")
			}
			return args[i+1], nil
		}
		if strings.HasPrefix(arg, "--env-file=") {
			return strings.TrimPrefix(arg, "--env-file="), nil
		}
		if strings.HasPrefix(arg, "-env-file=") {
			return strings.TrimPrefix(arg, "-env-file="), nil
		}
	}
	return "", nil
}

func buildLookupFromArgs(args []string) (envLookup, error) {
	envFile, err := extractEnvFileFlag(args)
	if err != nil {
		return nil, err
	}
	if envFile == "" {
		return makeEnvLookup(nil), nil
	}
	fileEnv, err := loadEnvFile(envFile)
	if err != nil {
		return nil, err
	}
	return makeEnvLookup(fileEnv), nil
}

func parseServeConfig(args []string, stderr io.Writer) (serveConfig, bool, error) {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return serveConfig{}, false, err
	}

	allowRegDefault, err := parseEnvBool(lookup, "TICKGO_ALLOW_REGISTRATION", true)
	if err != nil {
		return serveConfig{}, false, err
	}
	trustProxyDefault, err := parseEnvBool(lookup, "TICKGO_TRUST_PROXY", false)
	if err != nil {
		return serveConfig{}, false, err
	}

	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", envOrDefault(lookup, "TICKGO_ADDR", defaultAddr), "HTTP listen address")
	dbPath := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "server SQLite database path")
	allowReg := fs.Bool("allow-registration", allowRegDefault, "allow /api/v1/auth/register")
	trustProxy := fs.Bool("trust-proxy", trustProxyDefault, "trust X-Forwarded-For from trusted reverse proxies")
	trustedProxiesRaw := fs.String("trusted-proxies", strings.TrimSpace(lookup("TICKGO_TRUSTED_PROXIES")), "optional comma-separated trusted proxy IPs/CIDRs (defaults to loopback and private ranges when --trust-proxy is enabled)")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return serveConfig{}, true, nil
		}
		return serveConfig{}, false, err
	}
	if fs.NArg() > 0 {
		return serveConfig{}, false, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	trustedProxies, err := api.ParseTrustedProxiesCSV(*trustedProxiesRaw)
	if err != nil {
		return serveConfig{}, false, fmt.Errorf("invalid TICKGO_TRUSTED_PROXIES / --trusted-proxies: %w", err)
	}

	return serveConfig{
		Addr:              strings.TrimSpace(*addr),
		DBPath:            strings.TrimSpace(*dbPath),
		AllowRegistration: *allowReg,
		TrustProxy:        *trustProxy,
		TrustedProxies:    trustedProxies,
		JWTSecret:         lookup("TICKGO_JWT_SECRET"),
		JWTSecretFile:     strings.TrimSpace(lookup("TICKGO_JWT_SECRET_FILE")),
		AdminEmail:        strings.TrimSpace(lookup("TICKGO_ADMIN_EMAIL")),
		AdminPassword:     lookup("TICKGO_ADMIN_PASSWORD"),
		AdminPasswordFile: strings.TrimSpace(lookup("TICKGO_ADMIN_PASSWORD_FILE")),
	}, false, nil
}

func readSecretValue(direct, filePath, name string) (string, error) {
	if direct != "" && filePath != "" {
		return "", fmt.Errorf("set only one of %s or %s_FILE, not both", name, name)
	}
	if filePath == "" {
		return direct, nil
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("read %s_FILE %q: %w", name, filePath, err)
	}
	return strings.TrimRight(string(raw), "\r\n"), nil
}

func requireExistingDB(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("database path (--db / TICKGO_DB_PATH) cannot be empty")
	}
	if trimmed == ":memory:" || strings.HasPrefix(trimmed, "file::memory:") {
		return nil
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("database file %q does not exist", trimmed)
		}
		return fmt.Errorf("stat database file %q: %w", trimmed, err)
	}
	if info.IsDir() {
		return fmt.Errorf("database path %q is a directory, not a SQLite file", trimmed)
	}
	return nil
}

func isWildcardAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return host == "" || host == "0.0.0.0" || host == "::"
}

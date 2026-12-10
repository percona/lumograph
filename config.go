package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LumoConfig is the global application configuration derived from CLI flags
type LumoConfig struct {
	Endpoint    string
	Service     string
	Node        string
	ClusterName string
	Database    string
	ReplSet     string
	Groups      map[string]struct{}
	OutDir      string
	Interval    string
	Start       time.Time
	End         time.Time
	Token       string
	Debug       bool
	InsecureTLS bool
}

const (
	timeFormat = "2006-01-02 15:04:05"

	getGraphsCommand    = "get-graphs"
	listGroupsCommand   = "list-groups"
	listServicesCommand = "list-services"
)

// durationRe matches a PromQL duration such as 30s, 5m, 1h30m or 7d, used by
// -last and by -interval (the query step and range selectors like [$interval])
var (
	durationRe     = regexp.MustCompile(`^(\d+(ms|s|m|h|d|w|y))+$`)
	durationPartRe = regexp.MustCompile(`(\d+)(ms|s|m|h|d|w|y)`)
)

// promUnits are the PromQL duration units; a year is always 365 days
var promUnits = map[string]time.Duration{
	"ms": time.Millisecond,
	"s":  time.Second,
	"m":  time.Minute,
	"h":  time.Hour,
	"d":  24 * time.Hour,
	"w":  7 * 24 * time.Hour,
	"y":  365 * 24 * time.Hour,
}

// loadConfig parses the command line, sets up logging and the HTTP client, and
// resolves tokens and the time range into a LumoConfig.
func loadConfig() (string, LumoConfig, error) {

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	command := os.Args[1]

	var cfg LumoConfig

	var startStr, endStr, lastStr, groupsStr string

	fs := flag.NewFlagSet(command, flag.ExitOnError)

	switch command {
	case getGraphsCommand:
		fs.StringVar(&cfg.Service, "service", "", "PMM Service name (required)")
		fs.StringVar(&cfg.Node, "node", "", "PMM Node name (optional)")
		fs.StringVar(&cfg.ClusterName, "cluster-name", "", "For cluster-based graphs (ie: PXC, Mongo, etc) (optional)")
		fs.StringVar(&cfg.Database, "database", "", "Filter for PostgreSQL databases (optional)")
		fs.StringVar(&cfg.ReplSet, "replset", "", "MongoDB replica set name (optional)")
		fs.StringVar(&groupsStr, "groups", "", "Comma-separated list of graph groups render (required)")
		fs.StringVar(&cfg.OutDir, "outdir", "", "Output directory for graphs (optional, defaults to service name)")
		fs.StringVar(&cfg.Interval, "interval", "5m", "Interval duration for graphs (e.g., 5m, 1h)")
		fs.StringVar(&startStr, "start", "", "Start time (YYYY-MM-DD HH:MM:SS, defaults to 24h before -end)")
		fs.StringVar(&endStr, "end", "", "End time (YYYY-MM-DD HH:MM:SS, defaults to now)")
		fs.StringVar(&lastStr, "last", "", "Relative lookback window (e.g., 30m, 12h, 7d); mutually exclusive with -start/-end")

	case listGroupsCommand, listServicesCommand:
	default:
		printUsage()
		os.Exit(1)
	}

	// Flags shared by both PMM commands
	if command != listGroupsCommand {
		fs.StringVar(&cfg.Endpoint, "endpoint", "", "PMM URL (required)")
		fs.StringVar(&cfg.Token, "token", "", "PMM API token (can also use PMM_TOKEN env var)")
		fs.BoolVar(&cfg.Debug, "debug", false, "Print detailed HTTP request and response information")
		fs.BoolVar(&cfg.InsecureTLS, "insecure-tls", false, "Disable TLS certificate verification (for self-signed certs)")
	}

	if err := fs.Parse(os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "error parsing flags: %v\n", err)
		os.Exit(1)
	}

	initLogger(cfg.Debug)

	configureHTTPClient(cfg.InsecureTLS)

	var err error

	// Both PMM commands need a token and an endpoint
	if command != listGroupsCommand {
		if cfg.Token, err = resolveToken(cfg.Token, "PMM_TOKEN"); err != nil {
			return command, cfg, err
		}

		if cfg.Endpoint == "" {
			return command, cfg, fmt.Errorf("%w: -endpoint flag is required", ErrFlagRequired)
		}

		if cfg.Token == "" {
			return command, cfg, fmt.Errorf("%w: -token flag is required", ErrFlagRequired)
		}
	}

	if command == getGraphsCommand {
		if cfg.Start, cfg.End, err = resolveTimeRange(startStr, endStr, lastStr); err != nil {
			return command, cfg, err
		}

		cfg.Groups = parseGroups(groupsStr)
	}

	return command, cfg, nil
}

// resolveToken returns the token from the -token flag, falling back to the
// named environment variable. Providing both is an error.
func resolveToken(cliToken, envVar string) (string, error) {

	envToken := os.Getenv(envVar)
	if cliToken != "" && envToken != "" {
		return "", fmt.Errorf("%w: -token and %s", ErrConflictingToken, envVar)
	}

	if cliToken == "" {
		return envToken, nil
	}

	return cliToken, nil
}

// resolveTimeRange returns the start and end of the graphs from -last, or from
// -start/-end (default: the last 24 hours).
func resolveTimeRange(startStr, endStr, lastStr string) (time.Time, time.Time, error) {

	now := time.Now()

	if lastStr != "" {
		if startStr != "" || endStr != "" {
			return time.Time{}, time.Time{}, ErrConflictingTimeFlags
		}

		dur, err := parseDuration(lastStr)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("-last: %w (got %q)", err, lastStr)
		}

		return now.Add(-dur), now, nil
	}

	end := now

	var err error

	if endStr != "" {
		if end, err = time.ParseInLocation(timeFormat, endStr, time.Local); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: -end: %w", ErrInvalidTime, err)
		}
	}

	// Without -start, show the 24 hours before -end
	start := end.Add(-24 * time.Hour)

	if startStr != "" {
		if start, err = time.ParseInLocation(timeFormat, startStr, time.Local); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: -start: %w", ErrInvalidTime, err)
		}
	}

	if !end.After(start) {
		return time.Time{}, time.Time{}, ErrInvalidTimeRange
	}

	return start, end, nil
}

// parseDuration converts a PromQL duration such as 1h30m into a time.Duration.
// time.ParseDuration can't be used because it lacks the d, w and y units.
func parseDuration(s string) (time.Duration, error) {

	if !durationRe.MatchString(s) {
		return 0, ErrInvalidDuration
	}

	var total time.Duration

	for _, m := range durationPartRe.FindAllStringSubmatch(s, -1) {

		n, err := strconv.ParseInt(m[1], 10, 64)
		unit := promUnits[m[2]]

		// Reject values too large to fit, instead of letting them wrap around
		if err != nil || time.Duration(n) > math.MaxInt64/unit || total+time.Duration(n)*unit < total {
			return 0, ErrInvalidDuration
		}

		total += time.Duration(n) * unit
	}

	if total == 0 {
		return 0, ErrInvalidDuration
	}

	return total, nil
}

// parseGroups splits the comma-separated -groups flag into a set, trimming
// whitespace and discarding empty entries.
func parseGroups(s string) map[string]struct{} {

	groups := make(map[string]struct{})

	for g := range strings.SplitSeq(s, ",") {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}

		groups[g] = struct{}{}
	}

	return groups
}

func printUsage() {
	fmt.Fprintf(os.Stderr, "--- Lumograph %s ---\n", Version)
	fmt.Fprintf(os.Stderr, "Usage of %s:\n\n", os.Args[0])
	fmt.Fprintf(os.Stderr, "Commands:\n")
	fmt.Fprintf(os.Stderr, "  get-graphs\t\tGenerates charts by querying a PMM endpoint.\n")
	fmt.Fprintf(os.Stderr, "  list-groups\t\tLists all available graph groups.\n")
	fmt.Fprintf(os.Stderr, "  list-services\t\tLists all available services from the PMM inventory API.\n\n")
	fmt.Fprintf(os.Stderr, "Run '%s <command> -h' to see flags for a specific command.\n", os.Args[0])
}

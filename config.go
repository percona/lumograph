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
	Endpoint        string
	Service         string
	Node            string
	ClusterName     string
	Database        string
	ReplSet         string
	Groups          map[string]struct{}
	OutDir          string
	Interval        string
	Start           time.Time
	End             time.Time
	Token           string
	DipperToken     string
	DipperProjectID string
	Hostname        string
	SyncDir         string
	Debug           bool
	InsecureTLS     bool
}

const (
	timeFormat = "2006-01-02 15:04:05"

	getGraphsCommand    = "get-graphs"
	listGroupsCommand   = "list-groups"
	listServicesCommand = "list-services"
	dipperSyncCommand   = "dipper-sync"
)

// lastDurationRe is a regular expression to parse the last duration flag
var lastDurationRe = regexp.MustCompile(`^([1-9]\d*)([mhd])$`)

// intervalRe matches a PromQL duration such as 30s, 5m or 1h30m; -interval is
// used both as the query step and inside range selectors like [$interval]
var (
	intervalRe     = regexp.MustCompile(`^(\d+(ms|s|m|h|d|w|y))+$`)
	intervalPartRe = regexp.MustCompile(`(\d+)(ms|s|m|h|d|w|y)`)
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

func parseFlags() (string, LumoConfig, error) {

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	command := os.Args[1]

	var cfg LumoConfig

	var startStr, endStr, lastStr, groupsStr string

	getCmd, listCmd, listServicesCmd, dipperSyncCmd := setupFlagSets(&cfg, &startStr, &endStr, &lastStr, &groupsStr)

	var activeCmd *flag.FlagSet

	switch command {
	case getGraphsCommand:
		activeCmd = getCmd
	case listGroupsCommand:
		activeCmd = listCmd
	case listServicesCommand:
		activeCmd = listServicesCmd
	case dipperSyncCommand:
		activeCmd = dipperSyncCmd
	default:
		printUsage()
		os.Exit(1)
	}

	if err := activeCmd.Parse(os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "error parsing flags: %v\n", err)
		os.Exit(1)
	}

	initLogger(cfg.Debug)

	configureHTTPClient(cfg.InsecureTLS)

	var err error

	switch command {
	case getGraphsCommand:
		if cfg.Token, err = resolveToken(cfg.Token, "PMM_TOKEN"); err != nil {
			return command, cfg, err
		}

		if cfg.Start, cfg.End, err = resolveTimeRanges(startStr, endStr, lastStr); err != nil {
			return command, cfg, err
		}

		cfg.Groups = parseGroups(groupsStr)

	case listServicesCommand:
		cfg.Token, err = resolveToken(cfg.Token, "PMM_TOKEN")
	case dipperSyncCommand:
		cfg.DipperToken, err = resolveToken(cfg.DipperToken, "DIPPER_TOKEN")

		// The sole positional argument is the directory of images to upload
		cfg.SyncDir = activeCmd.Arg(0)
	}

	return command, cfg, err
}

func setupFlagSets(cfg *LumoConfig, startStr, endStr, lastStr, groupsStr *string) (*flag.FlagSet, *flag.FlagSet, *flag.FlagSet, *flag.FlagSet) {

	getGraphsCmd := flag.NewFlagSet(getGraphsCommand, flag.ExitOnError)
	listGroupsCmd := flag.NewFlagSet(listGroupsCommand, flag.ExitOnError)
	listServicesCmd := flag.NewFlagSet(listServicesCommand, flag.ExitOnError)
	dipperSyncCmd := flag.NewFlagSet(dipperSyncCommand, flag.ExitOnError)

	getGraphsCmd.StringVar(&cfg.Endpoint, "endpoint", "", "PMM URL (required)")
	getGraphsCmd.StringVar(&cfg.Service, "service", "", "PMM Service name (required)")
	getGraphsCmd.StringVar(&cfg.Node, "node", "", "PMM Node name (optional)")
	getGraphsCmd.StringVar(&cfg.ClusterName, "cluster-name", "", "For cluster-based graphs (ie: PXC, Mongo, etc) (optional)")
	getGraphsCmd.StringVar(&cfg.Database, "database", "", "Filter for PostgreSQL databases (optional)")
	getGraphsCmd.StringVar(&cfg.ReplSet, "replset", "", "MongoDB replica set name (optional)")
	getGraphsCmd.StringVar(groupsStr, "groups", "", "Comma-separated list of graph groups render (required)")
	getGraphsCmd.StringVar(&cfg.OutDir, "outdir", "", "Output directory for graphs (optional, defaults to service name)")
	getGraphsCmd.StringVar(&cfg.Interval, "interval", "5m", "Interval duration for graphs (e.g., 5m, 1h)")
	getGraphsCmd.StringVar(startStr, "start", "", "Start time (YYYY-MM-DD HH:MM:SS, defaults to 24h ago)")
	getGraphsCmd.StringVar(endStr, "end", "", "End time (YYYY-MM-DD HH:MM:SS, defaults to now)")
	getGraphsCmd.StringVar(lastStr, "last", "", "Relative lookback window (e.g., 30m, 12h, 7d); mutually exclusive with -start/-end")
	getGraphsCmd.StringVar(&cfg.Token, "token", "", "PMM API token (can also use PMM_TOKEN env var)")
	getGraphsCmd.BoolVar(&cfg.Debug, "debug", false, "Print detailed HTTP request and response information")
	getGraphsCmd.BoolVar(&cfg.InsecureTLS, "insecure-tls", false, "Disable TLS certificate verification (for self-signed certs)")

	listGroupsCmd.BoolVar(&cfg.Debug, "debug", false, "Print detailed HTTP request and response information")
	listGroupsCmd.BoolVar(&cfg.InsecureTLS, "insecure-tls", false, "Disable TLS certificate verification (for self-signed certs)")

	listServicesCmd.StringVar(&cfg.Endpoint, "endpoint", "", "PMM endpoint URL (required)")
	listServicesCmd.StringVar(&cfg.Token, "token", "", "Service account PMM API token (can also use PMM_TOKEN env var)")
	listServicesCmd.BoolVar(&cfg.Debug, "debug", false, "Print detailed HTTP request and response information")
	listServicesCmd.BoolVar(&cfg.InsecureTLS, "insecure-tls", false, "Disable TLS certificate verification (for self-signed certs)")

	dipperSyncCmd.StringVar(&cfg.DipperToken, "token", "", "Dipper API token (required, can also use DIPPER_TOKEN env var)")
	dipperSyncCmd.StringVar(&cfg.DipperProjectID, "projectid", "", "Dipper project ID (required)")
	dipperSyncCmd.StringVar(&cfg.Hostname, "hostname", "", "Hostname associated with the images (required)")

	dipperSyncCmd.Usage = dipperSyncUsage(dipperSyncCmd)

	return getGraphsCmd, listGroupsCmd, listServicesCmd, dipperSyncCmd
}

// dipperSyncUsage returns a usage function that documents the positional argument.
func dipperSyncUsage(fs *flag.FlagSet) func() {

	return func() {
		fmt.Fprintf(os.Stderr, "Usage: %s dipper-sync [flags] <image-directory>\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Compresses the images in <image-directory> and uploads them to Dipper.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}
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

func resolveTimeRanges(startStr, endStr, lastStr string) (time.Time, time.Time, error) {

	now := time.Now()

	if lastStr != "" {
		if startStr != "" || endStr != "" {
			return time.Time{}, time.Time{}, ErrConflictingTimeFlags
		}

		dur, err := parseLastDuration(lastStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}

		return now.Add(-dur), now, nil
	}

	start, end := now.Add(-24*time.Hour), now

	var err error

	if startStr != "" {
		if start, err = time.ParseInLocation(timeFormat, startStr, time.Local); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: -start: %w", ErrInvalidTime, err)
		}
	}

	if endStr != "" {
		if end, err = time.ParseInLocation(timeFormat, endStr, time.Local); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: -end: %w", ErrInvalidTime, err)
		}
	}

	if !end.After(start) {
		return time.Time{}, time.Time{}, ErrInvalidTimeRange
	}

	return start, end, nil
}

// parseLastDuration parses a relative duration like "30m", "12h", or "7d".
func parseLastDuration(s string) (time.Duration, error) {

	matches := lastDurationRe.FindStringSubmatch(s)
	if matches == nil {
		return 0, ErrInvalidLastDuration
	}

	n, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidLastDuration, err)
	}

	switch matches[2] {
	case "m":
		return time.Duration(n) * time.Minute, nil
	case "h":
		return time.Duration(n) * time.Hour, nil
	case "d":
		return time.Duration(n) * 24 * time.Hour, nil
	default:
		return 0, ErrInvalidLastDuration
	}
}

// parseInterval converts a PromQL duration such as 1h30m into a time.Duration.
// time.ParseDuration can't be used because it lacks the d, w and y units.
func parseInterval(s string) (time.Duration, error) {

	if !intervalRe.MatchString(s) {
		return 0, ErrInvalidInterval
	}

	var total time.Duration

	for _, m := range intervalPartRe.FindAllStringSubmatch(s, -1) {

		n, err := strconv.ParseInt(m[1], 10, 64)
		unit := promUnits[m[2]]

		// Reject values too large to fit, instead of letting them wrap around
		if err != nil || time.Duration(n) > math.MaxInt64/unit || total+time.Duration(n)*unit < total {
			return 0, ErrInvalidInterval
		}

		total += time.Duration(n) * unit
	}

	if total == 0 {
		return 0, ErrInvalidInterval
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
	fmt.Fprintf(os.Stderr, "  list-services\t\tLists all available services from the PMM inventory API.\n")
	fmt.Fprintf(os.Stderr, "  dipper-sync\t\tCompresses a directory of images and uploads them to Dipper.\n\n")
	fmt.Fprintf(os.Stderr, "Run '%s <command> -h' to see flags for a specific command.\n", os.Args[0])
}

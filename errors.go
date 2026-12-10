package main

import "errors"

// Configuration & Validation Errors
var (
	ErrMissingTitle  = errors.New("missing a 'title'")
	ErrMissingGroup  = errors.New("missing 'groups'")
	ErrMissingSeries = errors.New("has no series defined")
	ErrMissingLegend = errors.New("has an empty 'legend'")
	ErrMissingExpr   = errors.New("has an empty 'expr'")
	ErrEmptyConfig   = errors.New("graph config is empty")
	ErrFlagRequired  = errors.New("flag is required")

	ErrConflictingTimeFlags = errors.New("-last cannot be combined with -start or -end")
	ErrInvalidTime          = errors.New("invalid time: expected YYYY-MM-DD HH:MM:SS")
	ErrInvalidTimeRange     = errors.New("-end must be after -start")
	ErrInvalidInterval      = errors.New("invalid -interval: expected a duration such as 30s, 5m or 1h")
	ErrIntervalTooLong      = errors.New("-interval must be shorter than the time range")
	ErrConflictingToken     = errors.New("provide the token by flag or environment variable, not both")
	ErrInvalidLastDuration  = errors.New("invalid -last duration: expected a positive value with unit m, h, or d (e.g., 30m, 12h, 7d)")
)

// API & Networking Errors
var (
	ErrCreateRequest        = errors.New("creating request")
	ErrExecRequest          = errors.New("executing request")
	ErrUnexpectedHTTPStatus = errors.New("unexpected HTTP status")
	ErrAPIStatus            = errors.New("API status")
	ErrFetchServices        = errors.New("error fetching services")
)

// PMM Auto-Discovery Errors
var (
	ErrServiceNotFound = errors.New("service not found")
	ErrNodeNameEmpty   = errors.New("node_name is empty")
)

// Graphing & Plotting Errors
var (
	ErrInitFonts          = errors.New("error initializing fonts")
	ErrNoValidPoints      = errors.New("no valid points found")
	ErrCreateOutput       = errors.New("creating output")
	ErrSavePlot           = errors.New("saving plot")
	ErrNoData             = errors.New("no data returned for any series")
	ErrGraphsFailed       = errors.New("graph(s) failed")
	ErrNoGraphsSaved      = errors.New("no graphs were saved: every graph returned no data")
	ErrQueryFailed        = errors.New("every query for this graph failed")
	ErrInvalidValueLength = errors.New("invalid value length")
	ErrInvalidValueType   = errors.New("invalid value type")
)

// Dashboard Fetching Errors
var (
	ErrSourceNotFound = errors.New("source path not found")
	ErrNoYamlFiles    = errors.New("no valid yaml source files found")
	ErrParsingYaml    = errors.New("error parsing YAML")
	ErrSubdirParse    = errors.New("error parsing subdir from name")
	ErrFetchingURL    = errors.New("error fetching URL")
	ErrHTTPDownload   = errors.New("could not download")
	ErrReadingResp    = errors.New("error reading response")
	ErrParsingJSON    = errors.New("error parsing JSON")
	ErrMarshalJSON    = errors.New("error marshaling JSON")
	ErrWritingFile    = errors.New("error writing file")
)

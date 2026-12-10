package main

import "errors"

// Configuration & Validation Errors
var (
	ErrFlagRequired = errors.New("flag is required")

	ErrConflictingTimeFlags = errors.New("-last cannot be combined with -start or -end")
	ErrInvalidTime          = errors.New("invalid time: expected YYYY-MM-DD HH:MM:SS")
	ErrInvalidTimeRange     = errors.New("-end must be after -start")
	ErrInvalidDuration      = errors.New("invalid duration: expected a value such as 30s, 5m, 1h30m or 7d")
	ErrIntervalTooLong      = errors.New("-interval must be shorter than the time range")
	ErrConflictingToken     = errors.New("provide the token by flag or environment variable, not both")
)

// API & Networking Errors
var (
	ErrCreateRequest        = errors.New("creating request")
	ErrExecRequest          = errors.New("executing request")
	ErrUnexpectedHTTPStatus = errors.New("unexpected HTTP status")
	ErrAPIStatus            = errors.New("API status")
	ErrFetchServices        = errors.New("error fetching services")
	ErrParsingJSON          = errors.New("error parsing JSON")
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
	ErrNoFileName         = errors.New("graph title has no letters or digits to name the file")
	ErrNoData             = errors.New("no data returned for any series")
	ErrGraphsFailed       = errors.New("graph(s) failed")
	ErrNoGraphsSaved      = errors.New("no graphs were saved: every graph returned no data")
	ErrQueryFailed        = errors.New("graph queries failed and nothing was drawn")
	ErrInvalidValueLength = errors.New("invalid value length")
	ErrInvalidValueType   = errors.New("invalid value type")
)

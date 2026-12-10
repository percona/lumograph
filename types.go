// Graph definitions, shared with the generator (rebuild-config.go) via the
// generate line in main.go; lumographs.go is built from these.

package main

// GraphConfig defines a single graph image
type GraphConfig struct {
	Title  string         `json:"title"`
	Unit   string         `json:"unit,omitempty"`
	Series []SeriesConfig `json:"series"`
}

// SeriesConfig defines info for each series within a graph
type SeriesConfig struct {
	Legend string `json:"legend"`
	Unit   string `json:"unit,omitempty"` // overrides the graph's unit in the legend table
	Expr   string `json:"expr"`
}

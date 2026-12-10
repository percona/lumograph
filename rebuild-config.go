//go:build ignore

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
)

// Base URL for downloading grafana dashboard definitions for PMM
const pmmBaseURL = "https://raw.githubusercontent.com/percona/pmm/refs/tags/v3.8.1/dashboards/dashboards/"

var (
	ErrUnexpectedHTTPStatus = errors.New("unexpected HTTP status")
	ErrGraphsNotFound       = errors.New("graphs not found upstream")
	ErrNoGraphs             = errors.New("no graph configs were processed")
	ErrBadDashboard         = errors.New("dashboard is missing 'name' or 'groups'")
	ErrBadGraph             = errors.New("graph cannot be drawn")

	// Path to graph yaml
	graphsPath = "resources/graphs"
)

// SeriesConfig and GraphConfig come from types.go (see the go:generate line in main.go)

type GrafanaDashboard struct {
	Panels []GrafanaPanel `json:"panels"`
}

type GrafanaPanel struct {
	FieldConfig struct {
		Defaults struct {
			Unit string `json:"unit"`
		} `json:"defaults"`
		// Per-series settings; options is a name or /regex/ for byName and byRegexp
		Overrides []struct {
			Matcher struct {
				ID      string `json:"id"`
				Options any    `json:"options"`
			} `json:"matcher"`
			Properties []struct {
				ID    string `json:"id"`
				Value any    `json:"value"`
			} `json:"properties"`
		} `json:"overrides"`
	} `json:"fieldConfig"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Yaxes []struct {
		Format string `json:"format"`
	} `json:"yaxes"`
	Targets []struct {
		Expr         string `json:"expr"`
		LegendFormat string `json:"legendFormat"`
	} `json:"targets"`
	Panels []GrafanaPanel `json:"panels,omitempty"`
}

type YamlConfig struct {
	Dashboards []YamlDashboard `yaml:"dashboards"`
}

type YamlDashboard struct {
	Name   string   `yaml:"name"`
	Groups []string `yaml:"groups"`
	Subdir string   `yaml:"subdir"`
	Graphs []string `yaml:"graphs"`
}

func main() {

	// Logger, shared with the app via logger.go (see the go:generate line in main.go)
	initLogger(false)

	// Get path to graphs yaml files
	// Every YAML file in resources/graphs, so a new file can't be silently skipped
	files, err := filepath.Glob(filepath.Join(graphsPath, "*.yaml"))
	if err != nil || len(files) == 0 {
		zap.S().Fatalf("no graph yaml files found in %s: %v", graphsPath, err)
	}

	// Group name -> graphs. A graph belongs to every group its dashboard lists.
	grouped := make(map[string][]GraphConfig)

	// Process each yaml file
	// Any failure aborts, so a release is never built with graphs silently missing
	for _, file := range files {
		zap.S().Infof("Processing %s...", file)

		if err := processYamlFile(file, grouped); err != nil {
			zap.S().Fatalf("%s: %v", file, err)
		}
	}

	if err := saveGraphConfigs(grouped); err != nil {
		zap.S().Fatal(err)
	}

	zap.S().Info("Generation Done.")
}

// processYamlFile converts every dashboard in file and adds its graphs to each
// of the dashboard's groups.
func processYamlFile(file string, grouped map[string][]GraphConfig) error {

	data, err := os.ReadFile(file) // #nosec
	if err != nil {
		return fmt.Errorf("error reading file: %w", err)
	}

	var config YamlConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("error parsing YAML: %w", err)
	}

	for _, dash := range config.Dashboards {
		if dash.Name == "" || len(dash.Groups) == 0 {
			return fmt.Errorf("%w: '%s'", ErrBadDashboard, dash.Name)
		}

		dashConfigs, err := fetchAndTransformDashboard(dash)
		if err != nil {
			return fmt.Errorf("%s: %w", dash.Name, err)
		}

		for _, g := range dash.Groups {
			grouped[g] = append(grouped[g], dashConfigs...)
		}
	}

	return nil
}

func fetchAndTransformDashboard(dash YamlDashboard) ([]GraphConfig, error) {

	// If the raw github path is different from the dashboard name
	subdir := dash.Subdir
	if subdir == "" {
		parts := strings.Split(dash.Name, "_")
		if len(parts) > 0 {
			subdir = parts[0]
		}
	}

	if subdir == "" {
		return nil, fmt.Errorf("%w: cannot parse subdir from name", ErrBadDashboard)
	}

	fetchUrl := pmmBaseURL + subdir + "/" + dash.Name + ".json"

	zap.S().Infof("  Fetching: %s", dash.Name)

	grafanaDash, err := downloadGrafanaDashboard(fetchUrl)
	if err != nil {
		return nil, err
	}

	configs, missing := mapGrafanaToLumo(dash, grafanaDash)
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %q", ErrGraphsNotFound, missing)
	}

	if len(configs) == 0 {
		return nil, ErrNoGraphs
	}

	// The app trusts this data as-is, so reject graphs it can't draw now
	for _, c := range configs {
		if len(c.Series) == 0 {
			return nil, fmt.Errorf("%w: '%s' has no series", ErrBadGraph, c.Title)
		}

		for _, s := range c.Series {
			if s.Legend == "" || s.Expr == "" {
				return nil, fmt.Errorf("%w: '%s' has a series with no legend or expression", ErrBadGraph, c.Title)
			}
		}
	}

	zap.S().Infof("  Successfully downloaded and processed %s", dash.Name)

	return configs, nil
}

// downloadGrafanaDashboard retries a few times so one network blip doesn't
// fail a release
func downloadGrafanaDashboard(url string) (*GrafanaDashboard, error) {

	const attempts = 3

	var err error

	for i := 1; i <= attempts; i++ {
		var dash *GrafanaDashboard

		if dash, err = downloadGrafanaDashboardOnce(url); err == nil {
			return dash, nil
		}

		if i < attempts {
			zap.S().Warnf("    attempt %d of %d failed, retrying: %v", i, attempts, err)
			time.Sleep(2 * time.Second)
		}
	}

	return nil, err
}

func downloadGrafanaDashboardOnce(url string) (*GrafanaDashboard, error) {

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error fetching %s: %w", url, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d", ErrUnexpectedHTTPStatus, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}

	var grafanaDash GrafanaDashboard
	if err := json.Unmarshal(body, &grafanaDash); err != nil {
		return nil, fmt.Errorf("error parsing JSON: %w", err)
	}

	return &grafanaDash, nil
}

// mapGrafanaToLumo converts the wanted panels into GraphConfigs. It also returns
// the wanted graph titles that were not found in the dashboard.
func mapGrafanaToLumo(dash YamlDashboard, grafanaDash *GrafanaDashboard) ([]GraphConfig, []string) {

	var lumoConfigs []GraphConfig

	// A O(1) lookup map of the graphs we want in our config, and the ones found
	wantedGraphs := make(map[string]bool)
	for _, g := range dash.Graphs {
		wantedGraphs[g] = true
	}

	found := make(map[string]bool)

	// Variable function definition
	var processPanels func(panels []GrafanaPanel)

	// Define function to process 'panels' from grafana JSON
	processPanels = func(panels []GrafanaPanel) {

		for _, p := range panels {

			// Recurse into this grafana "row" which contains graphs
			if p.Type == "row" {
				processPanels(p.Panels)
				continue
			}

			// Only 'timeseries' and 'graph' types are supported
			if p.Type != "timeseries" && p.Type != "graph" {
				continue
			}

			// Some titles have space at the end (PMM-15308), trim it before comparing
			p.Title = strings.TrimSpace(p.Title)

			// If we don't want this graph, skip and go to next
			if !wantedGraphs[p.Title] {
				continue
			}

			found[p.Title] = true

			unit := ""
			if len(p.Yaxes) > 0 {
				unit = p.Yaxes[0].Format
			}

			// If the unit is set in the field config, use it
			if len(p.FieldConfig.Defaults.Unit) > 0 {
				unit = p.FieldConfig.Defaults.Unit
			}

			// Extract each series PromQL expression
			series := make([]SeriesConfig, 0, len(p.Targets))
			for _, t := range p.Targets {

				cleanExpr := strings.ReplaceAll(t.Expr, "\n", " ")
				cleanExpr = strings.ReplaceAll(cleanExpr, "\r", "")

				// Replace some PromQL variables that don't matter to us
				cleanExpr = strings.ReplaceAll(cleanExpr, "$environment", ".*")

				// Upstream bug: this series is a 0-1 fraction on a 0-100 percent graph
				if p.Title == "CPU Usage" && t.LegendFormat == "Max Core Utilization" {
					cleanExpr = "(" + cleanExpr + ") * 100"
				}

				series = append(series, SeriesConfig{
					Legend: t.LegendFormat,
					Unit:   seriesUnit(&p, t.LegendFormat),
					Expr:   cleanExpr,
				})
			}

			// Special case for "I/O"
			title := strings.ReplaceAll(p.Title, "I/O", "IO")

			// Add to our global config
			lumoConfigs = append(lumoConfigs, GraphConfig{
				Title:  title,
				Unit:   unit,
				Series: series,
			})

			zap.S().Infof("    Added %s graph", p.Title)
		}
	}

	processPanels(grafanaDash.Panels)

	var missing []string

	for _, g := range dash.Graphs {
		if !found[g] {
			missing = append(missing, g)
		}
	}

	return lumoConfigs, missing
}

// seriesUnit returns the unit a panel override sets for the series with this
// legend (matched by name or /regex/, like Grafana), or "" for the panel's unit.
func seriesUnit(p *GrafanaPanel, legend string) string {

	unit := ""

	for _, o := range p.FieldConfig.Overrides {

		opt, _ := o.Matcher.Options.(string)

		switch o.Matcher.ID {
		case "byName":
			if opt != legend {
				continue
			}
		case "byRegexp":
			re, err := regexp.Compile(strings.TrimSuffix(strings.TrimPrefix(opt, "/"), "/"))
			if err != nil || !re.MatchString(legend) {
				continue
			}
		default:
			continue
		}

		// Later overrides win, as in Grafana
		for _, prop := range o.Properties {
			if v, ok := prop.Value.(string); ok && prop.ID == "unit" {
				unit = v
			}
		}
	}

	return unit
}

// saveGraphConfigs writes out graphs.go, containing the native struct definitions
// for all the graphs that LumoGraph can create
func saveGraphConfigs(grouped map[string][]GraphConfig) error {

	if len(grouped) == 0 {
		return ErrNoGraphs
	}

	var sb strings.Builder
	sb.WriteString("// Code generated by rebuild-config.go. DO NOT EDIT.\n\n")
	sb.WriteString("package main\n\n")
	sb.WriteString("var LumoGraphs = map[string][]GraphConfig{\n")

	var keys []string
	for k := range grouped {
		keys = append(keys, k)
	}

	// Sort by the group names
	sort.Strings(keys)

	// Loop over group names and write out graph definitions
	for _, k := range keys {

		fmt.Fprintf(&sb, "\t%q: {\n", k)

		for _, c := range grouped[k] {

			fmt.Fprintf(&sb, "\t\t{\n")
			fmt.Fprintf(&sb, "\t\t\tTitle:  %q,\n", c.Title)
			fmt.Fprintf(&sb, "\t\t\tUnit:   %q,\n", c.Unit)
			fmt.Fprintf(&sb, "\t\t\tSeries: []SeriesConfig{\n")

			for _, s := range c.Series {
				fmt.Fprintf(&sb, "\t\t\t\t{\n")
				fmt.Fprintf(&sb, "\t\t\t\t\tLegend: %q,\n", s.Legend)

				if s.Unit != "" {
					fmt.Fprintf(&sb, "\t\t\t\t\tUnit: %q,\n", s.Unit)
				}

				fmt.Fprintf(&sb, "\t\t\t\t\tExpr:   %q,\n", s.Expr)
				fmt.Fprintf(&sb, "\t\t\t\t},\n")
			}

			fmt.Fprintf(&sb, "\t\t\t},\n")
			fmt.Fprintf(&sb, "\t\t},\n")
		}

		sb.WriteString("\t},\n")
	}

	sb.WriteString("}\n")

	// gofmt the output so a regenerate matches the committed file
	src, err := format.Source([]byte(sb.String()))
	if err != nil {
		return fmt.Errorf("error formatting lumographs.go: %w", err)
	}

	// #nosec
	if err := os.WriteFile("lumographs.go", src, 0o644); err != nil {
		return fmt.Errorf("error writing lumographs.go: %w", err)
	}

	zap.S().Infof("-> Successfully generated lumographs.go")

	return nil
}

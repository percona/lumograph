// The get-graphs command, in reading order: loop over the groups, set up the run,
// then name and render each graph.

package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.uber.org/zap"
)

// executeGetGraphs renders every graph of every requested group into cfg.OutDir.
// A graph with no data gets a "no data" chart and a warning; other errors are failures.
func executeGetGraphs(cfg *LumoConfig) {

	if err := resolveGetGraphsConfig(cfg); err != nil {
		zap.S().Fatal(err)
	}

	// Output path -> every chart written so far
	written := make(map[string]GraphConfig)

	failed, noData := 0, 0

	// Sorted, so name.png vs name_2.png is the same on every run
	for _, group := range slices.Sorted(maps.Keys(cfg.Groups)) {

		graphs, exists := LumoGraphs[group]
		if !exists {
			zap.S().Errorf("error: requested group '%s' does not exist in the predefined configurations", group)

			failed++

			continue
		}

		for _, graph := range graphs {

			err := renderGraphOnce(cfg, &graph, written)

			switch {
			case err == nil:
			case errors.Is(err, ErrNoData):
				zap.S().Warnf("graph '%s': %v", graph.Title, err)

				noData++
			default:
				zap.S().Errorf("error generating graph '%s': %v", graph.Title, err)

				failed++
			}
		}
	}

	// Exit non-zero so scripts don't treat this as success
	if failed > 0 {
		zap.S().Fatalf("%v: %d failed, %d saved", ErrGraphsFailed, failed, len(written))
	}

	// Only "no data" charts: likely the wrong service, node or time range
	if len(written) == noData {
		zap.S().Fatal(ErrNoGraphsSaved)
	}
}

// resolveGetGraphsConfig validates the get-graphs flags, registers the fonts,
// fills in node and cluster from the PMM service, and creates the output folder.
func resolveGetGraphsConfig(cfg *LumoConfig) error {

	if err := validateGetGraphsFlags(cfg); err != nil {
		return fmt.Errorf("error: %w", err)
	}

	// Register the embedded fonts used for the legend table before any rendering
	if err := initFonts(); err != nil {
		return fmt.Errorf("%w: %w", ErrInitFonts, err)
	}

	// Look up the service; a failed request is reported as-is, not as "not found"
	services, err := fetchServices(cfg)
	if err != nil {
		return err
	}

	i := slices.IndexFunc(services, func(s PMMService) bool { return s.ServiceName == cfg.Service })
	if i < 0 {
		return fmt.Errorf("%w: '%s'", ErrServiceNotFound, cfg.Service)
	}

	service := services[i]

	// -node overrides the node name PMM reports for the service
	if cfg.Node == "" {
		cfg.Node = service.NodeName
	}

	if cfg.Node == "" {
		return fmt.Errorf("%w: service '%s' has no node name. Use the -node flag to supply the correct node name for this service", ErrNodeNameEmpty, cfg.Service)
	}

	if cfg.ClusterName == "" {
		cfg.ClusterName = service.ClusterName
	}

	if cfg.OutDir == "" {
		cfg.OutDir = cfg.Service
	}

	if err := os.MkdirAll(cfg.OutDir, 0o750); err != nil {
		return fmt.Errorf("%w: '%s': %w", ErrCreateOutput, cfg.OutDir, err)
	}

	return nil
}

func validateGetGraphsFlags(cfg *LumoConfig) error {

	if cfg.Service == "" {
		return fmt.Errorf("%w: -service flag is required", ErrFlagRequired)
	}

	if len(cfg.Groups) == 0 {
		return fmt.Errorf("%w: -groups flag is required", ErrFlagRequired)
	}

	// The MongoDB replset and sharding groups filter on the replica set name
	for _, group := range []string{"replset", "sharding"} {
		if _, exists := cfg.Groups[group]; exists && cfg.ReplSet == "" {
			return fmt.Errorf("%w: -replset flag is required for the %s group", ErrFlagRequired, group)
		}
	}

	interval, err := parseDuration(cfg.Interval)
	if err != nil {
		return fmt.Errorf("-interval: %w (got %q)", err, cfg.Interval)
	}

	if timeRange := cfg.End.Sub(cfg.Start); interval >= timeRange {
		return fmt.Errorf("%w: %s is not shorter than %s (-interval defaults to 5m)", ErrIntervalTooLong, cfg.Interval, timeRange)
	}

	return nil
}

// nonAlnumRe matches the characters a file name replaces with _
var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

// renderGraphOnce picks the graph's file name, skips graphs already written in
// this run, and then fetches, draws and saves it. ErrNoData means a "no data"
// chart was saved instead.
func renderGraphOnce(cfg *LumoConfig, graphConfig *GraphConfig, written map[string]GraphConfig) error {

	// Name the file after the last " - " part of the raw title that isn't only a
	// $variable: "$node_name - Total Commands/Sec" and "Oplog GB/Hour - $service_name"
	// both name the graph, not the server.
	var nameBase string

	for part := range strings.SplitSeq(graphConfig.Title, " - ") {
		if !strings.HasPrefix(part, "$") || strings.Contains(part, " ") {
			nameBase = part
		}
	}

	// snake_case: lower-case, each run of other characters becomes one _
	fileName := strings.Trim(nonAlnumRe.ReplaceAllString(strings.ToLower(nameBase), "_"), "_")
	if fileName == "" {
		return fmt.Errorf("%w: %q", ErrNoFileName, graphConfig.Title)
	}

	base := filepath.Join(cfg.OutDir, fileName)
	outputFile := base + ".png"

	graphConfig.Title = substituteVariables(graphConfig.Title, cfg)

	for n := 2; ; n++ {

		prev, ok := written[outputFile]
		if !ok {
			break
		}

		// The same graph can be listed more than once, or in several requested groups
		if prev.Title == graphConfig.Title && slices.Equal(prev.Series, graphConfig.Series) {
			zap.S().Debugf("Graph '%s' already rendered", graphConfig.Title)
			return nil
		}

		// A different graph already uses this file name
		outputFile = fmt.Sprintf("%s_%d.png", base, n)
	}

	zap.S().Infof("Generating graph '%s'", graphConfig.Title)

	err := fetchAndWriteGraph(cfg, graphConfig, outputFile)

	// An empty or failed graph still gets a "no data" chart, so an image left by
	// an earlier run can't be mistaken for this run's time range
	if errors.Is(err, ErrNoData) || errors.Is(err, ErrQueryFailed) {
		if writeErr := writeNoDataGraph(cfg, graphConfig.Title, outputFile); writeErr != nil {
			return writeErr
		}
	}

	if err == nil || errors.Is(err, ErrNoData) {
		written[outputFile] = *graphConfig
	}

	return err
}

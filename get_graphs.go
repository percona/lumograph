package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.uber.org/zap"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"gonum.org/v1/plot"
	"gonum.org/v1/plot/font"
	"gonum.org/v1/plot/vg"
)

//go:embed resources/fonts/Inter_18pt-Medium.ttf
var mediumFontTTF []byte

//go:embed resources/fonts/Inter_18pt-Bold.ttf
var boldFontTTF []byte

var mediumFont = font.Font{Typeface: "Medium", Size: vg.Points(10)}
var boldFont = font.Font{Typeface: "Bold", Weight: xfont.WeightBold, Size: vg.Points(10)}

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
	services, err := fetchServices(cfg.Endpoint, cfg.Token, cfg.Debug)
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

	// MongoDB replset graph group requires the -replset flag
	if _, exists := cfg.Groups["replset"]; exists && cfg.ReplSet == "" {
		return fmt.Errorf("%w: -replset flag is required", ErrFlagRequired)
	}

	if cfg.OutDir == "" {
		cfg.OutDir = cfg.Service
	}

	if err := os.MkdirAll(cfg.OutDir, 0o750); err != nil {
		return fmt.Errorf("%w: '%s': %w", ErrCreateOutput, cfg.OutDir, err)
	}

	return nil
}

// renderGraphGroup renders every graph in the group and returns how many failed.
// Graphs that return no data are skipped with a warning, not counted as failures.
func renderGraphGroup(cfg *LumoConfig, graphGroup string, written map[string]GraphConfig) int {

	graphConfigs, exists := LumoGraphs[graphGroup]
	if !exists {
		zap.S().Errorf("error: requested group '%s' does not exist in the predefined configurations", graphGroup)
		return 1
	}

	failed := 0

	for _, graphConfig := range graphConfigs {

		err := renderGraphOnce(cfg, &graphConfig, written)

		switch {
		case err == nil:
		case errors.Is(err, ErrNoData):
			zap.S().Warnf("skipping graph '%s': %v", graphConfig.Title, err)
		default:
			zap.S().Errorf("error generating graph '%s': %v", graphConfig.Title, err)

			failed++
		}
	}

	return failed
}

// renderGraphOnce picks the graph's file name, skips graphs already written in
// this run, and then fetches, draws and saves it.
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

	if nameBase == "" {
		nameBase = "untitled_graph"
	}

	base := filepath.Join(cfg.OutDir, toSnakeCase(nameBase))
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

	if err := fetchAndWriteGraph(cfg, graphConfig, outputFile); err != nil {
		return err
	}

	written[outputFile] = *graphConfig

	return nil
}

func validateGetGraphsFlags(cfg *LumoConfig) error {

	if cfg.Service == "" {
		return fmt.Errorf("%w: -service flag is required", ErrFlagRequired)
	}

	if len(cfg.Groups) == 0 {
		return fmt.Errorf("%w: -groups flag is required", ErrFlagRequired)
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

func initFonts() error {

	ttf, err := opentype.Parse(mediumFontTTF)
	if err != nil {
		return fmt.Errorf("error parsing embedded font: %w", err)
	}

	ttfBold, err := opentype.Parse(boldFontTTF)
	if err != nil {
		return fmt.Errorf("error parsing embedded bold font: %w", err)
	}

	font.DefaultCache.Add([]font.Face{
		{
			Font: mediumFont,
			Face: ttf,
		},
		{
			Font: boldFont,
			Face: ttfBold,
		},
	})

	plot.DefaultFont = mediumFont

	return nil
}

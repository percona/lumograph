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

func prepareGetGraphs(cfg *LumoConfig) error {

	if err := validateGetGraphsFlags(cfg); err != nil {
		return fmt.Errorf("error: %w", err)
	}

	// Register the embedded fonts used for the legend table before any rendering
	if err := initFonts(); err != nil {
		return fmt.Errorf("%w: %w", ErrInitFonts, err)
	}

	// Get info about this service
	service, err := getServiceByName(cfg.Endpoint, cfg.Token, cfg.Service)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrServiceNotFound, err)
	}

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

	if err := validateGraphConfigs(graphConfigs); err != nil {
		zap.S().Errorf("validation error in group '%s': %v", graphGroup, err)
		return 1
	}

	failed := 0

	for _, graphConfig := range graphConfigs {

		err := renderGraph(cfg, &graphConfig, written)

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

func renderGraph(cfg *LumoConfig, graphConfig *GraphConfig, written map[string]GraphConfig) error {

	// Name the file from the title before variables are filled in, so a
	// "$service_name" part can be recognized and skipped
	base := strings.TrimSuffix(graphOutputPath(cfg.OutDir, graphConfig.Title), ".png")

	graphConfig.Title = interpolateGraphConfig(graphConfig.Title, cfg)
	outputFile := base + ".png"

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

	if err := generateGraph(cfg, graphConfig, outputFile); err != nil {
		return err
	}

	written[outputFile] = *graphConfig

	return nil
}

// graphOutputPath names the file after the last " - " part of the raw title
// that isn't only a $variable: both "$node_name - Total Commands/Sec" and
// "Oplog GB/Hour - $service_name" name the graph, not the server.
func graphOutputPath(outDir, title string) string {

	var nameBase string

	for part := range strings.SplitSeq(title, " - ") {
		if !strings.HasPrefix(part, "$") || strings.Contains(part, " ") {
			nameBase = part
		}
	}

	if nameBase == "" {
		nameBase = "untitled_graph"
	}

	return filepath.Join(outDir, toSnakeCase(nameBase)+".png")
}

func validateGetGraphsFlags(cfg *LumoConfig) error {

	if cfg.Endpoint == "" {
		return fmt.Errorf("%w: -endpoint flag is required", ErrFlagRequired)
	}

	if cfg.Service == "" {
		return fmt.Errorf("%w: -service flag is required", ErrFlagRequired)
	}

	if cfg.Token == "" {
		return fmt.Errorf("%w: -token flag is required", ErrFlagRequired)
	}

	if len(cfg.Groups) == 0 {
		return fmt.Errorf("%w: -groups flag is required", ErrFlagRequired)
	}

	interval, err := parseInterval(cfg.Interval)
	if err != nil {
		return fmt.Errorf("%w (got %q)", err, cfg.Interval)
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

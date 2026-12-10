package main

//go:generate go run rebuild-config.go resources/graphs

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"

	"go.uber.org/zap"
)

var Version = "dev"

func main() {

	cmd, cfg, err := parseFlags()
	if err != nil {
		zap.S().Fatalf("error: %v", err)
	}

	zap.S().Infof("--- Lumograph %s ---", Version)

	switch cmd {
	case listGroupsCommand:
		executeListGroups()
	case listServicesCommand:
		executeListServices(&cfg)
	case getGraphsCommand:
		executeGetGraphs(&cfg)
	case dipperSyncCommand:
		executeDipperSync(&cfg)
	}
}

func executeListGroups() {

	_, _ = fmt.Fprintf(os.Stdout, "-- Available Graph Groups:\n")

	groups := slices.Collect(maps.Keys(LumoGraphs))

	sort.Strings(groups)

	for _, g := range groups {
		_, _ = fmt.Fprintf(os.Stdout, "  - %s\n", g)
	}
}

func executeListServices(cfg *LumoConfig) {

	if cfg.Endpoint == "" {
		zap.S().Fatalf("%v: -endpoint flag is required", ErrFlagRequired)
	}

	if cfg.Token == "" {
		zap.S().Fatalf("%v: -token flag is required", ErrFlagRequired)
	}

	if err := listServices(cfg.Endpoint, cfg.Token, cfg.Debug); err != nil {
		zap.S().Fatalf("Failed to retrieve services: %v", err)
	}
}

func executeGetGraphs(cfg *LumoConfig) {

	if err := prepareGetGraphs(cfg); err != nil {
		zap.S().Fatal(err)
	}

	// Output path -> every chart written so far
	written := make(map[string]GraphConfig)

	failed := 0
	for graphGroup := range cfg.Groups {
		failed += renderGraphGroup(cfg, graphGroup, written)
	}

	// Exit non-zero so scripts (ie: a following dipper-sync) don't treat this as success
	if failed > 0 || len(written) == 0 {
		zap.S().Fatalf("%v: %d failed, %d saved", ErrGraphsFailed, failed, len(written))
	}
}

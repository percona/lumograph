package main

//go:generate go run rebuild-config.go types.go logger.go resources/graphs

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

	cmd, cfg, err := loadConfig()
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

func executeGetGraphs(cfg *LumoConfig) {

	if err := resolveGetGraphsConfig(cfg); err != nil {
		zap.S().Fatal(err)
	}

	// Output path -> every chart written so far
	written := make(map[string]GraphConfig)

	failed := 0
	for graphGroup := range cfg.Groups {
		failed += renderGraphGroup(cfg, graphGroup, written)
	}

	// Exit non-zero so scripts don't treat this as success
	if failed > 0 {
		zap.S().Fatalf("%v: %d failed, %d saved", ErrGraphsFailed, failed, len(written))
	}

	if len(written) == 0 {
		zap.S().Fatal(ErrNoGraphsSaved)
	}
}

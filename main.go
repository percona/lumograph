package main

//go:generate go run rebuild-config.go types.go logger.go resources/graphs

import (
	"errors"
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

// executeListServices prints every PMM service to stdout, grouped by service
// type, with each group sorted by service name.
func executeListServices(cfg *LumoConfig) {

	services, err := fetchServices(cfg)
	if err != nil {
		zap.S().Fatalf("Failed to retrieve services: %v", err)
	}

	// Group the services by their type
	byType := make(map[string][]string)
	for _, service := range services {
		if service.ServiceName == "" {
			continue
		}

		byType[service.ServiceType] = append(byType[service.ServiceType], service.ServiceName)
	}

	// Sort the service types so the groups are emitted deterministically
	types := slices.Collect(maps.Keys(byType))
	sort.Strings(types)

	for _, sType := range types {
		names := byType[sType]
		sort.Strings(names)

		_, _ = fmt.Fprintf(os.Stdout, "%s:\n", sType)

		for _, name := range names {
			_, _ = fmt.Fprintf(os.Stdout, "  - %s\n", name)
		}
	}
}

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

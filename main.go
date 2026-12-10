package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"

	"go.uber.org/zap"
)

//go:generate go run rebuild-config.go types.go logger.go resources/graphs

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

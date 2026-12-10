package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"go.uber.org/zap"
)

//nolint:tagliatelle // JSON is returned by Grafana
type PMMService struct {
	ServiceName string `json:"service_name"`
	ServiceType string `json:"service_type"`
	NodeName    string `json:"node_name"`
	ClusterName string `json:"cluster"`
}

func fetchServices(endpoint, token string, debug bool) ([]PMMService, error) {

	// Handle trailing slash in endpoint URL
	urlPath, err := url.JoinPath(strings.TrimRight(endpoint, "/"), "v1/management/services")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCreateRequest, err)
	}

	var response struct {
		Services []PMMService `json:"services"`
	}

	if err := pmmRequest(http.MethodGet, urlPath, token, debug, &response); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetchServices, err)
	}

	return response.Services, nil
}

// executeListServices prints every PMM service to stdout, grouped by service
// type, with each group sorted by service name.
func executeListServices(cfg *LumoConfig) {

	services, err := fetchServices(cfg.Endpoint, cfg.Token, cfg.Debug)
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

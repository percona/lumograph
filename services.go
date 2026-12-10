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
)

//nolint:tagliatelle // JSON is returned by Grafana
type PMMService struct {
	ServiceName string `json:"service_name"`
	ServiceType string `json:"service_type"`
	NodeName    string `json:"node_name"`
	ClusterName string `json:"cluster"`
}

func getPmmServices(endpoint, token string, debug bool) ([]PMMService, error) {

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

// Query PMM to get a list of all services, and display the result grouped by
// service type, with each group sorted by service name.
func listServices(endpoint, token string, debug bool) error {

	services, err := getPmmServices(endpoint, token, debug)
	if err != nil {
		return err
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

	return nil
}

func getServiceByName(endpoint, token, serviceName string) (PMMService, error) {

	services, err := getPmmServices(endpoint, token, false)
	if err != nil {
		return PMMService{}, fmt.Errorf("failed to fetch services: %w", err)
	}

	for _, s := range services {
		if s.ServiceName == serviceName {
			return s, nil
		}
	}

	return PMMService{}, fmt.Errorf("%w: '%s'", ErrServiceNotFound, serviceName)
}

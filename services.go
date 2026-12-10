package main

import (
	"fmt"
	"net/http"
)

//nolint:tagliatelle // JSON is returned by Grafana
type PMMService struct {
	ServiceName string `json:"service_name"`
	ServiceType string `json:"service_type"`
	NodeName    string `json:"node_name"`
	ClusterName string `json:"cluster"`
}

// fetchServices lists every service in the PMM inventory
func fetchServices(cfg *LumoConfig) ([]PMMService, error) {

	var response struct {
		Services []PMMService `json:"services"`
	}

	if err := pmmRequest(cfg, http.MethodGet, "v1/management/services", nil, &response); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetchServices, err)
	}

	return response.Services, nil
}

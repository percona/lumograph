// Everything that talks to PMM: the HTTP client, the inventory (services) API,
// and the VictoriaMetrics query_range requests behind each chart.

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// httpClient is the shared HTTP client used for all PMM API requests.
var httpClient = http.DefaultClient

// configureHTTPClient configures the shared HTTP client. When insecure is true,
// TLS certificate verification is disabled to support endpoints that present
// self-signed certificates (the -insecure-tls flag).
func configureHTTPClient(insecure bool) {

	if !insecure {
		return
	}

	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		zap.S().Fatal("error: unexpected default HTTP transport type")
	}

	clone := transport.Clone()
	clone.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // -insecure-tls explicitly disables verification for self-signed certs

	httpClient = &http.Client{Transport: clone}
}

// pmmRequest sends a bodyless request for path (plus query) on the PMM endpoint
// with the bearer token, and decodes a 200 JSON response into out. With -debug,
// the request and response are logged with the token redacted.
func pmmRequest(cfg *LumoConfig, method, path string, query url.Values, out any) error {

	// JoinPath copes with a trailing slash on the endpoint
	reqURL, err := url.JoinPath(cfg.Endpoint, path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCreateRequest, err)
	}

	if len(query) > 0 {
		reqURL += "?" + query.Encode()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, reqURL, http.NoBody)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCreateRequest, err)
	}

	req.Header.Set("Authorization", "Bearer "+cfg.Token)

	if cfg.Debug {
		redacted := req.Clone(ctx)
		redacted.Header.Set("Authorization", "Bearer REDACTED")

		if dump, err := httputil.DumpRequestOut(redacted, true); err == nil {
			zap.S().Debugf("--- DEBUG: HTTP Request ---\n%s\n---------------------------", dump)
		}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrExecRequest, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if cfg.Debug {
		if dump, err := httputil.DumpResponse(resp, true); err == nil {
			zap.S().Debugf("--- DEBUG: HTTP Response for %s ---\n%s\n----------------------------", reqURL, dump)
		}
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %d", ErrUnexpectedHTTPStatus, resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: %w", ErrParsingJSON, err)
	}

	return nil
}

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

// VMResponse represents a query response from Victoria Metrics API
type VMResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
			Values [][]interface{}   `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// fetchAllSeries queries every series concurrently. Failed and empty queries
// are logged and left nil, so the result lines up with the series slice. It
// also returns how many queries failed.
func fetchAllSeries(cfg *LumoConfig, series []SeriesConfig) ([]*VMResponse, int) {

	responses := make([]*VMResponse, len(series))

	var (
		wg     sync.WaitGroup
		failed atomic.Int32
	)

	for i, s := range series {
		wg.Go(func() {
			vmResp, err := fetchSeries(cfg, s.Expr)
			if err != nil {
				zap.S().Errorf("error: query failed for %s: %v", s.Legend, err)
				failed.Add(1)

				return
			}

			if len(vmResp.Data.Result) == 0 {
				zap.S().Warnf("warning: no data returned for %s", s.Legend)
				return
			}

			responses[i] = vmResp
		})
	}

	wg.Wait()

	return responses, int(failed.Load())
}

// fetchSeries queries the PMM VictoriaMetrics query_range API for one expression
func fetchSeries(cfg *LumoConfig, expr string) (*VMResponse, error) {

	q := url.Values{}
	q.Set("query", substituteVariables(expr, cfg))
	q.Set("step", cfg.Interval)
	q.Set("start", strconv.FormatInt(cfg.Start.Unix(), 10))
	q.Set("end", strconv.FormatInt(cfg.End.Unix(), 10))

	var vmResp VMResponse

	if err := pmmRequest(cfg, http.MethodPost, "victoriametrics/prometheus/api/v1/query_range", q, &vmResp); err != nil {
		return nil, err
	}

	if vmResp.Status != "success" {
		return nil, fmt.Errorf("%w: %s", ErrAPIStatus, vmResp.Status)
	}

	return &vmResp, nil
}

// substituteVariables replaces the $variables (ie: $service_name, $interval) in
// a graph title or PromQL expression with values from cfg.
func substituteVariables(s string, cfg *LumoConfig) string {

	s = strings.ReplaceAll(s, "$service_name", cfg.Service)
	s = strings.ReplaceAll(s, "$ns_service_name", cfg.Service)

	s = strings.ReplaceAll(s, "$interval", cfg.Interval)

	if cfg.Node != "" {
		s = strings.ReplaceAll(s, "$node_name", cfg.Node)
	}

	// For Async, PXC, GR, and MongoDB clusters
	if cfg.ClusterName != "" {
		s = strings.ReplaceAll(s, "$cluster", cfg.ClusterName)
		s = strings.ReplaceAll(s, "$replication_set", cfg.ClusterName)
	}

	// For MongoDB replica sets
	if cfg.ReplSet != "" {
		s = strings.ReplaceAll(s, "$set", cfg.ReplSet)
		s = strings.ReplaceAll(s, "$rs_nm", cfg.ReplSet)
	}

	// Replication Lag: every secondary of the replica set chosen by -replset
	s = strings.ReplaceAll(s, "$secondary", ".*")

	// For PGSQL group; cfg is shared by concurrent fetches, so don't modify it
	database := cfg.Database
	if database == "" {
		database = ".*"
	}

	s = strings.ReplaceAll(s, "$database", database)

	return strings.TrimSpace(s)
}

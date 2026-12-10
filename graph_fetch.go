package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// fetchSeries queries the PMM VictoriaMetrics query_range API for one expression
func fetchSeries(lumoConfig *LumoConfig, expr string) (*VMResponse, error) {

	// Handle trailing slash in endpoint URL
	urlPath, err := url.JoinPath(strings.TrimRight(lumoConfig.Endpoint, "/"), "victoriametrics/prometheus/api/v1/query_range")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCreateRequest, err)
	}

	// Construct the query parameters
	q := url.Values{}
	q.Set("query", interpolateGraphConfig(expr, lumoConfig))
	q.Set("step", lumoConfig.Interval)
	q.Set("start", strconv.FormatInt(lumoConfig.Start.Unix(), 10))
	q.Set("end", strconv.FormatInt(lumoConfig.End.Unix(), 10))

	var vmResp VMResponse

	if err := pmmRequest(http.MethodPost, urlPath+"?"+q.Encode(), lumoConfig.Token, lumoConfig.Debug, &vmResp); err != nil {
		return nil, err
	}

	if vmResp.Status != "success" {
		return nil, fmt.Errorf("%w: %s", ErrAPIStatus, vmResp.Status)
	}

	return &vmResp, nil
}

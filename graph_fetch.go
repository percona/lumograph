package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"

	"go.uber.org/zap"
)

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

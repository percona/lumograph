package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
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

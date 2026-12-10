package main

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// formatValue formats val according to unit. Unknown units fall back to formatDefault.
func formatValue(val float64, unit string) string {

	switch unit {
	case bytes_str, decbytes_str:
		return formatBytes(val, byteBase(unit))
	case percent_str:
		return fmt.Sprintf("%.2f%%", val)
	case percentunit_str:
		return fmt.Sprintf("%.2f%%", val*100)
	case seconds_str:
		return formatDefault(val) + " s"
	default:
		return formatDefault(val)
	}
}

var byteSuffixes = []string{"B", "KB", "MB", "GB", "TB"}

// byteBase returns the multiplier between byte units, or 0 if unit isn't a byte unit.
func byteBase(unit string) float64 {

	switch unit {
	case bytes_str:
		return 1024
	case decbytes_str:
		return 1000
	default:
		return 0
	}
}

// formatBytes scales val by base (1024 or 1000) and formats to 2 decimal places.
func formatBytes(val, base float64) string {

	i := 0
	for math.Abs(val) >= base && i < len(byteSuffixes)-1 {
		val /= base
		i++
	}

	return fmt.Sprintf("%.2f %s", val, byteSuffixes[i])
}

// formatDefault formats val with commas and decimal places based on magnitude.
func formatDefault(val float64) string {

	// Get the absolute value of the input value
	absVal := math.Abs(val)

	// If the absolute value is less than 100, return the value as a string with 4 decimal places
	if absVal < 100 {
		return fmt.Sprintf("%.4f", val)
	}

	// If the absolute value is more than 100, but less than 1000,
	// return the value as a string with 2 decimal places
	if absVal < 1000 {
		return fmt.Sprintf("%.2f", val)
	}

	// If the absolute value is more than 1000, return the value as a string with no decimal places
	str := fmt.Sprintf("%.0f", val)
	if absVal <= 9999 {
		return str
	}

	// If the value is negative, set the isNegative flag to true
	isNegative := false
	if strings.HasPrefix(str, "-") {
		isNegative = true
		str = str[1:]
	}

	// Create a byte slice to store the formatted value
	var result []byte

	// Negative numbers are handled differently. Iterate backwards and construct the formatted number
	for i := len(str) - 1; i >= 0; i-- {

		if (len(str)-1-i)%3 == 0 && i != len(str)-1 {
			result = append([]byte{','}, result...)
		}

		result = append([]byte{str[i]}, result...)
	}

	if isNegative {
		result = append([]byte{'-'}, result...)
	}

	return string(result)
}

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

func toSnakeCase(s string) string {

	return strings.Trim(nonAlnumRe.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

func interpolateGraphConfig(s string, cfg *LumoConfig) string {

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

	// For PGSQL group; cfg is shared by concurrent fetches, so don't modify it
	database := cfg.Database
	if database == "" {
		database = ".*"
	}

	s = strings.ReplaceAll(s, "$database", database)

	return strings.TrimSpace(s)
}

func validateGraphConfigs(configs []GraphConfig) error {

	if len(configs) == 0 {
		return ErrEmptyConfig
	}

	for i, cfg := range configs {

		if cfg.Title == "" {
			return fmt.Errorf("graph configuration at index %d %w", i, ErrMissingTitle)
		}

		if len(cfg.Groups) == 0 {
			return fmt.Errorf("graph configuration '%s' (index %d) %w", cfg.Title, i, ErrMissingGroup)
		}

		if len(cfg.Series) == 0 {
			return fmt.Errorf("graph configuration '%s' (index %d) %w", cfg.Title, i, ErrMissingSeries)
		}

		for j, series := range cfg.Series {

			if series.Legend == "" {
				return fmt.Errorf("graph configuration '%s' (index %d) series index %d %w", cfg.Title, i, j, ErrMissingLegend)
			}

			if series.Expr == "" {
				return fmt.Errorf("graph configuration '%s' (index %d) series index %d %w", cfg.Title, i, j, ErrMissingExpr)
			}
		}
	}

	return nil
}

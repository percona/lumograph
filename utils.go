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

// formatDefault formats val with decimal places based on magnitude, and
// thousands separators from 10,000 up.
func formatDefault(val float64) string {

	switch absVal := math.Abs(val); {
	case absVal < 100:
		return fmt.Sprintf("%.4f", val)
	case absVal < 1000:
		return fmt.Sprintf("%.2f", val)
	case absVal <= 9999:
		return fmt.Sprintf("%.0f", val)
	}

	digits := strings.TrimPrefix(fmt.Sprintf("%.0f", val), "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}

	if val < 0 {
		return "-" + digits
	}

	return digits
}

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

func toSnakeCase(s string) string {

	return strings.Trim(nonAlnumRe.ReplaceAllString(strings.ToLower(s), "_"), "_")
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

// How each Grafana unit is shown, on the Y axis and in the legend table, kept side
// by side so the two always agree.

package main

import (
	"fmt"
	"math"
	"strings"

	"gonum.org/v1/plot"
)

// Grafana unit names that change how values are shown
const (
	ops_str         = "ops"
	bytes_str       = "bytes"
	decbytes_str    = "decbytes"
	percent_str     = "percent"
	percentunit_str = "percentunit"
	seconds_str     = "s"
)

var byteSuffixes = []string{"B", "KB", "MB", "GB", "TB"}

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

// UnitYTicker labels Y-axis ticks in the graph's unit, matching the legend table.
type UnitYTicker struct {
	Unit string
}

func (t UnitYTicker) Ticks(minVal, maxVal float64) []plot.Tick {

	// Byte units: place ticks on round numbers of one byte unit (ie: 2 MB, 4 MB),
	// not on round decimal values that print as 2.38 MB.
	if base := byteBase(t.Unit); base > 0 {
		return byteTicks(minVal, maxVal, base)
	}

	ticks := plot.DefaultTicks{}.Ticks(minVal, maxVal)
	for i := range ticks {
		if ticks[i].Label == "" {
			continue // Skip minor ticks
		}

		ticks[i].Label = t.formatTick(ticks[i].Value)
	}

	return ticks
}

// byteTicks picks one unit for the whole axis from the largest value, lets
// DefaultTicks choose round numbers in that unit, and labels them all with it.
func byteTicks(minVal, maxVal, base float64) []plot.Tick {

	scale, i := 1.0, 0
	for math.Max(math.Abs(minVal), math.Abs(maxVal))/scale >= base && i < len(byteSuffixes)-1 {
		scale *= base
		i++
	}

	ticks := plot.DefaultTicks{}.Ticks(minVal/scale, maxVal/scale)
	for j := range ticks {
		if ticks[j].Label != "" {
			ticks[j].Label = fmt.Sprintf("%.4g %s", ticks[j].Value, byteSuffixes[i])
		}

		ticks[j].Value *= scale
	}

	return ticks
}

// formatTick formats a Y-axis tick in the same unit as the legend table (formatValue)
func (t UnitYTicker) formatTick(val float64) string {

	switch t.Unit {
	case percent_str:
		return fmt.Sprintf("%.4g%%", val)
	case percentunit_str:
		return fmt.Sprintf("%.4g%%", val*100)
	}

	absVal := math.Abs(val)

	var labelStr string

	switch {
	case absVal >= 1000000:
		labelStr = fmt.Sprintf("%.1fM", val/1000000)
	case absVal >= 1000:
		labelStr = fmt.Sprintf("%.1fK", val/1000)
	default:
		labelStr = fmt.Sprintf("%.4g", val) // fractional ticks (ie: 0.4, 1.5) keep their decimals
	}

	if t.Unit == ops_str {
		labelStr += " ops/s"
	}

	return labelStr
}

// yAxisMax pads the top of the Y axis by 10% so small values (ie: 0.001s of
// lag) still fill the chart. Data that never goes above zero keeps a 0..1 axis,
// and percent axes stop at 100% when the data does.
func yAxisMax(maxY float64, unit string) float64 {

	if maxY <= 0 {
		return 1
	}

	padded := maxY * 1.1

	switch {
	case unit == percentunit_str && maxY <= 1:
		return min(padded, 1)
	case unit == percent_str && maxY <= 100:
		return min(padded, 100)
	default:
		return padded
	}
}

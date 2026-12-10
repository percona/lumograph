package main

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"time"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"
)

const (
	legendPadding = 8

	// Unit strings
	ops_str         = "ops"
	bytes_str       = "bytes"
	decbytes_str    = "decbytes"
	percent_str     = "percent"
	percentunit_str = "percentunit"
	seconds_str     = "s"

	timeLabelFormat = "15:04"
	dateLabelFormat = "Jan 02"
)

// Palette is a slice of Color{}s derived from Grafana's "classic" palette
var Palette = []color.Color{
	color.RGBA{R: 0x73, G: 0xBF, B: 0x69, A: 255}, // rgb(115, 191, 105)
	color.RGBA{R: 0xF2, G: 0xCC, B: 0x0C, A: 255}, // rgb(242, 204, 12)
	color.RGBA{R: 0x8A, G: 0xB8, B: 0xFF, A: 255}, // rgb(138, 184, 255)
	color.RGBA{R: 0xFF, G: 0x78, B: 0x0A, A: 255}, // rgb(255, 120, 10)
	color.RGBA{R: 0xF2, G: 0x49, B: 0x5C, A: 255}, // rgb(242, 73, 92)
	color.RGBA{R: 0x57, G: 0x94, B: 0xF2, A: 255}, // rgb(87, 148, 242)
	color.RGBA{R: 0xB8, G: 0x77, B: 0xD9, A: 255}, // rgb(184, 119, 217)
	color.RGBA{R: 0x70, G: 0x5D, B: 0xA0, A: 255}, // rgb(112, 93, 160)
	color.RGBA{R: 0x37, G: 0x87, B: 0x2D, A: 255}, // rgb(55, 135, 45)
	color.RGBA{R: 0xFA, G: 0xDE, B: 0x2A, A: 255}, // rgb(250, 222, 42)
}

// xAxisStepHours returns the clock-aligned major-tick/grid interval for a span.
func xAxisStepHours(spanHours float64) int {

	switch {
	case spanHours > 47*24:
		return 24
	case spanHours > 23*24:
		return 48
	case spanHours > 9*24:
		return 24
	case spanHours > 6*24:
		return 12
	case spanHours > 4*24:
		return 8
	case spanHours > 3*24:
		return 6
	case spanHours > 2*24:
		return 4
	case spanHours > 1*24:
		return 3
	default:
		return 1
	}
}

// xAxisStepMinutes returns the major-tick interval for spans of 2 hours or less.
func xAxisStepMinutes(spanHours float64) int {

	switch {
	case spanHours > 1:
		return 15
	case spanHours > 0.5:
		return 10
	default:
		return 5
	}
}

// TimeAxisTicker places major x-axis ticks on a clock-aligned interval (see
// xAxisStepHours); the plot's grid draws its vertical lines at these ticks.
// Dates (Jan 02) are shown under the first tick of each calendar day.
type TimeAxisTicker struct{}

func (TimeAxisTicker) Ticks(minVal, maxVal float64) []plot.Tick {

	if maxVal <= minVal {
		t := time.Unix(int64(minVal), 0).Local()

		return []plot.Tick{{
			Value: minVal,
			Label: t.Format(timeLabelFormat) + "\n" + t.Format(dateLabelFormat),
		}}
	}

	var ticks []plot.Tick

	// Windows of 2 hours or less get minute ticks; whole hours could be too few, or none
	spanHours := (maxVal - minVal) / 3600
	if spanHours <= 2 {
		ticks = minuteTicks(minVal, maxVal, xAxisStepMinutes(spanHours))
	} else {
		ticks = wallClockTicks(minVal, maxVal, xAxisStepHours(spanHours))
	}

	var prevDay time.Time

	for i := range ticks {
		t := time.Unix(int64(ticks[i].Value), 0).Local()
		label := t.Format(timeLabelFormat)

		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
		if i == 0 || !day.Equal(prevDay) {
			label += "\n" + t.Format(dateLabelFormat)
			prevDay = day
		} else {
			label += "\n " // keep two-line height so times align
		}

		ticks[i].Label = label
	}

	return ticks
}

// wallClockTicks returns ticks from minVal to maxVal every stepHours hours,
// aligned to the local clock (ie: 00:00, 06:00, 12:00 for a 6-hour step).
func wallClockTicks(minVal, maxVal float64, stepHours int) []plot.Tick {

	var ticks []plot.Tick

	// Align on the local wall clock; time.Truncate works on absolute time and
	// lands off the hour in zones such as UTC+5:30.
	m := time.Unix(int64(minVal), 0).Local()

	t := time.Date(m.Year(), m.Month(), m.Day(), m.Hour(), 0, 0, 0, time.Local)
	if float64(t.Unix()) < minVal {
		t = t.Add(time.Hour)
	}

	for t.Hour()%stepHours != 0 {
		t = t.Add(time.Hour)
	}

	for float64(t.Unix()) <= maxVal {
		ticks = append(ticks, plot.Tick{Value: float64(t.Unix()), Label: " "})

		// Step by wall-clock hours so DST changes don't shift the grid; if the
		// target hour doesn't exist, move on to the next aligned hour.
		next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+stepHours, 0, 0, 0, time.Local)
		for !next.After(t) || next.Hour()%stepHours != 0 {
			next = next.Add(time.Hour)
		}

		t = next
	}

	return ticks
}

// minuteTicks returns ticks from minVal to maxVal every stepMinutes minutes,
// aligned to the local clock (ie: 10:15, 10:30, 10:45 for a 15-minute step).
func minuteTicks(minVal, maxVal float64, stepMinutes int) []plot.Tick {

	var ticks []plot.Tick

	m := time.Unix(int64(minVal), 0).Local()
	step := time.Duration(stepMinutes) * time.Minute

	t := time.Date(m.Year(), m.Month(), m.Day(), m.Hour(), m.Minute()/stepMinutes*stepMinutes, 0, 0, time.Local)
	if float64(t.Unix()) < minVal {
		t = t.Add(step)
	}

	for ; float64(t.Unix()) <= maxVal; t = t.Add(step) {
		ticks = append(ticks, plot.Tick{Value: float64(t.Unix()), Label: " "})
	}

	return ticks
}

type HLine struct {
	Y     float64
	Color color.Color
	Width vg.Length
}

func (l HLine) Plot(c draw.Canvas, plt *plot.Plot) {
	_, trY := plt.Transforms(&c)
	y := trY(l.Y)
	c.StrokeLine2(draw.LineStyle{Color: l.Color, Width: l.Width}, c.Min.X, y, c.Max.X, y)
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

// SeriesData represents the data for a single series
type SeriesData struct {
	Points plotter.XYs
	Min    float64
	Max    float64
	Sum    float64
	Count  float64
}

// parseSeriesData parses the values from the VMResponse and returns a SeriesData struct
func parseSeriesData(values [][]interface{}) (SeriesData, error) {

	seriesData := SeriesData{
		Points: make(plotter.XYs, 0, len(values)),
		Min:    math.MaxFloat64,
		Max:    -math.MaxFloat64,
		Sum:    0.0,
		Count:  0.0,
	}

	for _, v := range values {

		if len(v) != 2 {
			return seriesData, fmt.Errorf("%w: invalid value length", ErrInvalidValueLength)
		}

		// Parse the timestamp and value from the VMResponse
		t, ok1 := v[0].(float64)
		valStr, ok2 := v[1].(string)

		// If the timestamp or value is not a float64 or string, return an error
		if !ok1 || !ok2 {
			return seriesData, fmt.Errorf("%w: invalid value type", ErrInvalidValueType)
		}

		// Parse the value from the string to a float64
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			return seriesData, fmt.Errorf("%w: invalid value type", ErrInvalidValueType)
		}

		// Prometheus may return +Inf, -Inf, or NaN; gonum plotter cannot render these.
		if math.IsInf(val, 0) || math.IsNaN(val) {
			continue
		}

		// Update the min value for this series
		if val < seriesData.Min {
			seriesData.Min = val
		}

		// Update the max value for this series
		if val > seriesData.Max {
			seriesData.Max = val
		}

		// Update the sum, and count for this series to calculate the average
		seriesData.Sum += val
		seriesData.Count++

		// Append the timestamp and value to the series data points
		seriesData.Points = append(seriesData.Points, plotter.XY{X: t, Y: val})
	}

	if seriesData.Count == 0 {
		return seriesData, fmt.Errorf("%w: no valid points", ErrNoValidPoints)
	}

	return seriesData, nil
}

// addVisualSeries creates the line and fill polygon for the series and adds them to the image.
func addVisualSeries(p *plot.Plot, seriesData SeriesData, baseColor color.Color) error {

	// Create the line for the series
	line, err := plotter.NewLine(seriesData.Points)
	if err != nil {
		return fmt.Errorf("%w: creating visual series line", err)
	}

	// Set the color of the line
	line.Color = baseColor

	// Add the line to the image
	p.Add(line)

	// Initialize the fill polygon for the series
	polyPts := make(plotter.XYs, len(seriesData.Points)+2)

	// Set the first point of the fill polygon to the first point of the series
	polyPts[0] = plotter.XY{X: seriesData.Points[0].X, Y: 0}

	// Set the remaining points of the fill polygon to the points of the series
	for j, pt := range seriesData.Points {
		polyPts[j+1] = pt
	}

	// Set the last point of the fill polygon to the last point of the series
	polyPts[len(polyPts)-1] = plotter.XY{X: seriesData.Points[len(seriesData.Points)-1].X, Y: 0}

	// Create the fill polygon for the series
	poly, err := plotter.NewPolygon(polyPts)
	if err != nil {
		return fmt.Errorf("%w: creating visual series polygon", err)
	}

	// Set the color of the fill polygon
	r, g, b, _ := baseColor.RGBA()
	poly.Color = color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 32} // #nosec
	poly.Width = 0

	// Add the fill polygon to the plot
	p.Add(poly)

	return nil
}

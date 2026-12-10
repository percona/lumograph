package main

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"go.uber.org/zap"
	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"
	"gonum.org/v1/plot/vg/vgimg"
)

// legendVarRe matches a {{label}} placeholder in a legend
var legendVarRe = regexp.MustCompile(`\{\{\s*\w+\s*\}\}`)

// fetchAllSeries queries every series concurrently. Failed and empty queries
// are logged and left nil, so the result lines up with the series slice. It
// also returns how many queries failed.
func fetchAllSeries(lumoConfig *LumoConfig, series []SeriesConfig) ([]*VMResponse, int) {

	responses := make([]*VMResponse, len(series))

	var (
		wg     sync.WaitGroup
		failed atomic.Int32
	)

	for i, s := range series {
		wg.Go(func() {
			vmResp, err := fetchSeries(lumoConfig, s.Expr)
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

// fetchAndWriteGraph fetches every series of the graph, draws the plot and the
// legend table, and saves the PNG to output.
func fetchAndWriteGraph(lumoConfig *LumoConfig, cfg *GraphConfig, output string) error {

	// Create a new plot
	p := plot.New()
	p.Title.Text = cfg.Title
	p.Title.Padding = 20
	p.X.Tick.Marker = HourlyTicker{}
	p.Y.Tick.Marker = UnitYTicker{Unit: cfg.Unit}
	p.Legend.Padding = legendPadding

	// Create a new grid for the plot
	grid := plotter.NewGrid()
	grid.Vertical = draw.LineStyle{Color: color.Gray{Y: 220}, Width: vg.Points(0.5)} // at the HourlyTicker ticks
	grid.Horizontal.Color = color.Gray{Y: 220}

	p.Add(grid)

	// Initialize the table rows for the legend table
	var tableRows []TableRow

	// Initialize the global maximum Y value for the plot
	globalMaxY := -math.MaxFloat64

	responses, failed := fetchAllSeries(lumoConfig, cfg.Series)

	// A server or query error is a failure, not an empty graph
	if failed == len(cfg.Series) {
		return fmt.Errorf("%w (%d queries)", ErrQueryFailed, failed)
	}

	colorIdx := 0

	for i, vmResp := range responses {

		s := cfg.Series[i]

		if vmResp == nil {
			continue // query failed or returned nothing; already logged
		}

		// Iterate over the results from the VMResponse
		for _, result := range vmResp.Data.Result {

			// Parse the series data from the VMResponse
			seriesData, err := parseSeriesData(result.Values)
			if err != nil {
				continue
			}

			// Update the global maximum Y value if the series data max is greater
			if seriesData.Max > globalMaxY {
				globalMaxY = seriesData.Max
			}

			// Legends may reference metric labels, ie: {{instance}}, typically from a group() PromQL function
			legendText := legendVarRe.ReplaceAllStringFunc(s.Legend, func(m string) string {
				if val, ok := result.Metric[strings.TrimSpace(strings.Trim(m, "{}"))]; ok {
					return val
				}

				return m
			})

			// Each plotted line gets the next palette color
			seriesColor := Palette[colorIdx%len(Palette)]
			colorIdx++

			// Add the visual series (ie: the graph line and fill polygon) to the plot
			if err := addVisualSeries(p, seriesData, seriesColor); err != nil {
				zap.S().Warnf("Error adding visual series: %v", err)
				continue
			}

			// Add the series data to the table rows for the legend table
			tableRows = append(tableRows, TableRow{
				Legend: legendText,
				Color:  seriesColor,
				Min:    seriesData.Min,
				Max:    seriesData.Max,
				Avg:    seriesData.Sum / seriesData.Count,
			})
		}
	}

	// Don't write an empty chart
	if len(tableRows) == 0 {
		return ErrNoData
	}

	// If the global maximum Y value is not the default value, add the maximum Y value line to the plot
	if globalMaxY != -math.MaxFloat64 {

		p.Y.Max = yAxisMax(globalMaxY, cfg.Unit)

		// Add a maximum Y value line to the plot
		p.Add(HLine{Y: p.Y.Max, Color: color.Gray{Y: 220}, Width: vg.Points(0.5)})
	}

	// Sort the table rows by average value in descending order
	sort.Slice(tableRows, func(i, j int) bool {
		return tableRows[i].Avg > tableRows[j].Avg
	})

	tableOffset := vg.Points(15*float64(len(tableRows)) + 30)

	// Create a new canvas for the image, which includes the plot area and the legend table
	c := vgimg.New(12*vg.Inch, 4*vg.Inch+tableOffset)

	// Create a new drawing context for the image canvas
	dc := draw.New(c)

	// Crop and draw the plot area into the image canvas
	plotCanvas := draw.Crop(dc, 0, 0, tableOffset, 0)
	p.Draw(plotCanvas)

	// If the graph title is not empty, add a line below the title
	if cfg.Title != "" {

		// Calculate the width of the title text so we know how long to draw the line below the title
		titleWidth := p.Title.TextStyle.Width(cfg.Title)
		extents := p.Title.TextStyle.FontExtents()
		lineY := plotCanvas.Max.Y - extents.Ascent - extents.Descent
		plotCanvas.StrokeLine2(draw.LineStyle{Color: color.Black, Width: vg.Points(1)},
			(plotCanvas.Max.X/2)-titleWidth/2, lineY, (plotCanvas.Max.X/2)+titleWidth/2, lineY)
	}

	// Draw the legend table canvas
	drawLegendTable(draw.Crop(dc, 0, 0, 0, -(4*vg.Inch)), tableRows, cfg.Unit)

	// Create the output file image
	f, err := os.Create(output) // #nosec
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCreateOutput, err)
	}

	defer func() { _ = f.Close() }()

	if _, err := (vgimg.PngCanvas{Canvas: c}).WriteTo(f); err != nil {
		return fmt.Errorf("%w: %w", ErrSavePlot, err)
	}

	zap.S().Infof("  -> Saved chart to '%s'", output)

	return nil
}

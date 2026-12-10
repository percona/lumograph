// Drawing one chart from start to finish: fonts, series lines, the legend table,
// the PNG file, and the "no data" chart.

package main

import (
	_ "embed"
	"fmt"
	"image/color"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.uber.org/zap"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"gonum.org/v1/plot"
	"gonum.org/v1/plot/font"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/text"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"
	"gonum.org/v1/plot/vg/vgimg"
)

//go:embed resources/fonts/Inter_18pt-Medium.ttf
var mediumFontTTF []byte

//go:embed resources/fonts/Inter_18pt-Bold.ttf
var boldFontTTF []byte

var mediumFont = font.Font{Typeface: "Medium", Size: vg.Points(10)}

var boldFont = font.Font{Typeface: "Bold", Weight: xfont.WeightBold, Size: vg.Points(10)}

func initFonts() error {

	ttf, err := opentype.Parse(mediumFontTTF)
	if err != nil {
		return fmt.Errorf("error parsing embedded font: %w", err)
	}

	ttfBold, err := opentype.Parse(boldFontTTF)
	if err != nil {
		return fmt.Errorf("error parsing embedded bold font: %w", err)
	}

	font.DefaultCache.Add([]font.Face{
		{
			Font: mediumFont,
			Face: ttf,
		},
		{
			Font: boldFont,
			Face: ttfBold,
		},
	})

	plot.DefaultFont = mediumFont

	return nil
}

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

// legendVarRe matches a {{label}} placeholder in a legend
var legendVarRe = regexp.MustCompile(`\{\{\s*\w+\s*\}\}`)

// TableRow represents a row in the legend-table of each graph
type TableRow struct {
	Legend string
	Unit   string
	Color  color.Color
	Min    float64
	Max    float64
	Avg    float64
}

// fetchAndWriteGraph fetches every series of the graph, draws the plot and the
// legend table, and saves the PNG to output.
func fetchAndWriteGraph(cfg *LumoConfig, graph *GraphConfig, output string) error {

	// Create a new plot
	p := plot.New()
	p.Title.Text = graph.Title
	p.Title.Padding = 20
	p.X.Tick.Marker = TimeAxisTicker{}
	p.Y.Tick.Marker = UnitYTicker{Unit: graph.Unit}

	// Create a new grid for the plot
	grid := plotter.NewGrid()
	grid.Vertical = draw.LineStyle{Color: color.Gray{Y: 220}, Width: vg.Points(0.5)} // at the TimeAxisTicker ticks
	grid.Horizontal.Color = color.Gray{Y: 220}

	p.Add(grid)

	// Initialize the table rows for the legend table
	var tableRows []TableRow

	// Initialize the global maximum Y value for the plot
	globalMaxY := -math.MaxFloat64

	// Each failed query is logged by fetchAllSeries; a graph missing a series is a failure
	responses, failed := fetchAllSeries(cfg, graph.Series)
	if failed > 0 {
		return fmt.Errorf("%w (%d of %d queries)", ErrQueryFailed, failed, len(graph.Series))
	}

	colorIdx := 0

	for i, vmResp := range responses {

		s := graph.Series[i]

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
			rowUnit := graph.Unit
			if s.Unit != "" {
				rowUnit = s.Unit
			}

			tableRows = append(tableRows, TableRow{
				Legend: legendText,
				Unit:   rowUnit,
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

		p.Y.Max = yAxisMax(globalMaxY, graph.Unit)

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
	if graph.Title != "" {

		// Calculate the width of the title text so we know how long to draw the line below the title
		titleWidth := p.Title.TextStyle.Width(graph.Title)
		extents := p.Title.TextStyle.FontExtents()
		lineY := plotCanvas.Max.Y - extents.Ascent - extents.Descent
		plotCanvas.StrokeLine2(draw.LineStyle{Color: color.Black, Width: vg.Points(1)},
			(plotCanvas.Max.X/2)-titleWidth/2, lineY, (plotCanvas.Max.X/2)+titleWidth/2, lineY)
	}

	// Draw the legend table canvas
	drawLegendTable(draw.Crop(dc, 0, 0, 0, -(4*vg.Inch)), tableRows)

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

// drawLegendTable is responsible for drawing the legend table at the bottom of the image
func drawLegendTable(tableCanvas draw.Canvas, rows []TableRow) {

	// Define the text styles for the legend table
	styleNormal := text.Style{Font: mediumFont, Color: color.Black, Handler: plot.DefaultTextHandler}
	styleBold := text.Style{Font: boldFont, Color: color.Black, Handler: plot.DefaultTextHandler}

	// Define the column widths
	colColor := vg.Points(10)
	colName := vg.Points(30)
	colMin := tableCanvas.Max.X * 0.55
	colMax := tableCanvas.Max.X * 0.70
	colAvg := tableCanvas.Max.X * 0.85

	// Draw the header row
	y := tableCanvas.Max.Y - vg.Points(15)
	tableCanvas.FillText(styleBold, vg.Point{X: colName, Y: y}, "Name")
	tableCanvas.FillText(styleBold, vg.Point{X: colMin, Y: y}, "Min")
	tableCanvas.FillText(styleBold, vg.Point{X: colMax, Y: y}, "Max")
	tableCanvas.FillText(styleBold, vg.Point{X: colAvg, Y: y}, "Average")

	sepStyle := draw.LineStyle{Color: color.Gray{Y: 220}, Width: vg.Points(0.5)}

	// Draw the data rows
	for _, row := range rows {

		// Draw the separator line
		lineY := y - vg.Points(4)
		tableCanvas.StrokeLine2(sepStyle, colColor, lineY, tableCanvas.Max.X, lineY)

		y -= vg.Points(15)

		// Draw the color box
		boxSize := vg.Points(8)
		tableCanvas.FillPolygon(row.Color, []vg.Point{
			{X: colColor, Y: y}, {X: colColor + boxSize, Y: y},
			{X: colColor + boxSize, Y: y + boxSize}, {X: colColor, Y: y + boxSize},
		})

		// Draw the series name text
		tableCanvas.FillText(styleNormal, vg.Point{X: colName, Y: y}, row.Legend)

		// Draw the min, max, and average values text
		tableCanvas.FillText(styleNormal, vg.Point{X: colMin, Y: y}, formatValue(row.Min, row.Unit))
		tableCanvas.FillText(styleNormal, vg.Point{X: colMax, Y: y}, formatValue(row.Max, row.Unit))
		tableCanvas.FillText(styleNormal, vg.Point{X: colAvg, Y: y}, formatValue(row.Avg, row.Unit))
	}
}

// writeNoDataGraph saves a chart with only the title and "No data" for the
// time range, in place of an image left by an earlier run.
func writeNoDataGraph(cfg *LumoConfig, title, output string) error {

	p := plot.New()
	p.Title.Text = title
	p.Title.Padding = 20
	p.HideAxes()

	p.X.Min, p.X.Max, p.Y.Min, p.Y.Max = 0, 1, 0, 1

	msg := fmt.Sprintf("No data from %s to %s", cfg.Start.Format(timeFormat), cfg.End.Format(timeFormat))

	labels, err := plotter.NewLabels(plotter.XYLabels{XYs: plotter.XYs{{X: 0.5, Y: 0.5}}, Labels: []string{msg}})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSavePlot, err)
	}

	labels.TextStyle[0].Font = p.X.Label.TextStyle.Font // same font as the chart text
	labels.TextStyle[0].XAlign = draw.XCenter
	labels.TextStyle[0].YAlign = draw.YCenter

	p.Add(labels)

	if err := p.Save(12*vg.Inch, 4*vg.Inch, output); err != nil {
		return fmt.Errorf("%w: %w", ErrSavePlot, err)
	}

	zap.S().Infof("  -> Saved 'no data' chart to '%s'", output)

	return nil
}

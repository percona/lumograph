// The X (time) axis: clock-aligned ticks and date labels.

package main

import (
	"time"

	"gonum.org/v1/plot"
)

// X-axis tick label formats
const (
	timeLabelFormat = "15:04"
	dateLabelFormat = "Jan 02"
)

// TimeAxisTicker places major x-axis ticks on a clock-aligned interval (see
// xAxisStep); the plot's grid draws its vertical lines at these ticks.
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

	// Steps under an hour need minute ticks; whole hours could be too few, or none
	if step := xAxisStep(time.Duration((maxVal - minVal) * float64(time.Second))); step < time.Hour {
		ticks = minuteTicks(minVal, maxVal, int(step.Minutes()))
	} else {
		ticks = wallClockTicks(minVal, maxVal, int(step.Hours()))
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

// xAxisStep returns the clock-aligned major-tick/grid interval for a span:
// minutes for spans of 2 hours or less, whole hours above that.
func xAxisStep(span time.Duration) time.Duration {

	const day = 24 * time.Hour

	switch {
	case span > 47*day:
		return 24 * time.Hour
	case span > 23*day:
		return 48 * time.Hour
	case span > 9*day:
		return 24 * time.Hour
	case span > 6*day:
		return 12 * time.Hour
	case span > 4*day:
		return 8 * time.Hour
	case span > 3*day:
		return 6 * time.Hour
	case span > 2*day:
		return 4 * time.Hour
	case span > day:
		return 3 * time.Hour
	case span > 2*time.Hour:
		return time.Hour
	case span > time.Hour:
		return 15 * time.Minute
	case span > 30*time.Minute:
		return 10 * time.Minute
	default:
		return 5 * time.Minute
	}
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

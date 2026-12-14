package calculation

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"

	"psxt_cal/internal/touchstone"
)

type Point struct {
	Hz float64
	DB [3]float64
}

type Result struct {
	Points    []Point
	Available [3]bool
	peaks     [][3]int
}

// Each prefix stores the first maximum of each curve, including its right endpoint.
func (r *Result) Maxima(hz float64) ([3]Point, bool) {
	var peaks [3]Point
	// Unit conversions from MHz and GHz can round the same endpoint differently.
	upper := math.Nextafter(math.Nextafter(hz, math.Inf(1)), math.Inf(1))
	end := sort.Search(len(r.Points), func(i int) bool { return r.Points[i].Hz > upper })
	if end == 0 {
		return peaks, false
	}
	for i, j := range r.peaks[end-1] {
		peaks[i] = r.Points[j]
	}
	return peaks, true
}

func Local(ctx context.Context, d *touchstone.Document, s Selection, readers, workers int, targetOhms float64) (*Result, error) {
	if err := s.Validate(len(d.Names)); err != nil {
		return nil, err
	}
	plan, err := compileCurves(s.Mode)
	if err != nil {
		return nil, err
	}
	step := len(s.Victim)
	var entries [][2]int
	for _, ports := range [][]int{s.FEXT, s.NEXT} {
		for i := 0; i < len(ports); i += step {
			for _, v := range s.Victim {
				for _, p := range ports[i : i+step] {
					entries = append(entries, [2]int{v, p})
				}
			}
		}
	}
	samples, err := d.ReadSelected(ctx, entries, readers, workers, targetOhms)
	if err != nil {
		return nil, err
	}
	result := &Result{Points: make([]Point, len(samples)), peaks: make([][3]int, len(samples)), Available: [3]bool{len(s.FEXT) > 0, len(s.NEXT) > 0, len(s.FEXT) > 0 && len(s.NEXT) > 0}}
	split := len(s.FEXT) * step
	workers = min(len(samples), max(1, workers))
	var wg sync.WaitGroup
	for k := range workers {
		wg.Go(func() {
			sums := make([]float64, len(plan.terms))
			for i := k; i < len(samples); i += workers {
				if ctx.Err() != nil {
					return
				}
				row := samples[i]
				db := plan.evaluate(row.Values[:split], row.Values[split:], sums)
				result.Points[i] = Point{Hz: row.Hz, DB: db}
			}
		})
	}
	wg.Wait()
	var peak [3]int
	for i, p := range result.Points {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for j, v := range p.DB {
			if math.IsNaN(v) || math.IsInf(v, 1) {
				return nil, fmt.Errorf("频率 %g Hz 的功率超出范围", p.Hz)
			}
			if v > result.Points[peak[j]].DB[j] {
				peak[j] = i
			}
		}
		result.peaks[i] = peak
	}
	return result, nil
}

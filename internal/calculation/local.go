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
	far, near := len(s.FEXT) > 0, len(s.NEXT) > 0
	result := &Result{Available: [3]bool{far, near, far && near}}
	plan, err := compileCurves(s.Mode, result.Available)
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
	split := len(s.FEXT) * step
	err = d.ReadSelected(ctx, entries, readers, workers, targetOhms, func(batch []touchstone.Sample) error {
		return result.appendBatch(ctx, plan, batch, split, workers)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Result) appendBatch(ctx context.Context, plan *curvePlan, batch []touchstone.Sample, split, workers int) error {
	const maxPoints = 4 << 20
	start := len(r.Points)
	if start+len(batch) > maxPoints {
		return fmt.Errorf("本地计算最多支持 %d 个频点", maxPoints)
	}
	r.Points = append(r.Points, make([]Point, len(batch))...)
	workers = min(len(batch), max(1, workers))
	var wg sync.WaitGroup
	for k := range workers {
		wg.Go(func() {
			sums := make([]float64, len(plan.terms))
			for i := k; i < len(batch); i += workers {
				if ctx.Err() != nil {
					return
				}
				row := batch[i]
				db := plan.evaluate(row.Values[:split], row.Values[split:], sums)
				r.Points[start+i] = Point{Hz: row.Hz, DB: db}
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	var peak [3]int
	if start > 0 {
		peak = r.peaks[start-1]
	}
	for i := start; i < len(r.Points); i++ {
		p := r.Points[i]
		for j, v := range p.DB {
			if !r.Available[j] {
				continue
			}
			if math.IsNaN(v) || math.IsInf(v, 1) {
				return fmt.Errorf("频率 %g Hz 的功率超出范围", p.Hz)
			}
			if v > r.Points[peak[j]].DB[j] {
				peak[j] = i
			}
		}
		r.peaks = append(r.peaks, peak)
	}
	return nil
}

package touchstone

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"sync"
)

type portChange struct {
	index           int
	gamma, transfer complex128
}

func (d *Document) changes(target float64) ([]portChange, error) {
	if target == 0 {
		return nil, nil
	}
	if !(target > 0) || math.IsInf(target, 0) {
		return nil, errors.New("目标阻抗必须为正实数")
	}
	var changes []portChange
	for k, z := range d.Reference {
		if z == target {
			continue
		}
		scale := max(target, z)
		a, b := target/scale, z/scale
		g := (a - b) / (a + b)
		if math.Abs(g) >= 1 {
			return nil, fmt.Errorf("端口 %d 阻抗比超出计算精度", k+1)
		}
		changes = append(changes, portChange{k, complex(g, 0), complex(2*math.Sqrt(a*b)/(a+b), 0)})
	}
	return changes, nil
}

// Changing one power-wave reference is a rank-one update. Keep row and column k
// intact until all other ports have received the reflected contribution.
func renormalize(ctx context.Context, s []complex128, n int, changes []portChange) error {
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		k, g := change.index, change.gamma
		row := s[k*n : (k+1)*n]
		den := 1 - g*row[k]
		if cmplx.Abs(den) < 1e-14 || cmplx.IsNaN(den) || cmplx.IsInf(den) {
			return fmt.Errorf("端口 %d 重归一化奇异或数值无效", k+1)
		}
		gain := change.transfer / den
		feedback := g / den
		for i := range n {
			if i == k {
				continue
			}
			dest := s[i*n : (i+1)*n]
			factor := dest[k] * feedback
			outgoing := dest[k] * gain
			if factor != 0 {
				for j, v := range row {
					dest[j] += factor * v
				}
			}
			dest[k] = outgoing
		}
		reflection := (row[k] - g) / den
		for j := range row {
			row[j] *= gain
		}
		row[k] = reflection
	}
	for _, v := range s {
		if cmplx.IsNaN(v) || cmplx.IsInf(v) {
			return errors.New("重归一化矩阵超出数值范围")
		}
	}
	return nil
}

func (d *Document) transformed(ctx context.Context, target float64, readers, workers int, consume func([]Sample) error) error {
	changes, err := d.changes(target)
	if err != nil {
		return err
	}
	n := len(d.Names)
	const budget = 256 << 20
	perMatrix := n * n * 16
	if perMatrix > budget {
		return fmt.Errorf("%d 端口的单频矩阵超过 256 MiB，无法重归一化", n)
	}
	batchSize := min(max(workers, 1), budget/perMatrix)
	return d.readBatches(ctx, nil, readers, batchSize, func(batch []Sample) error {
		errs := make([]error, len(batch))
		var wg sync.WaitGroup
		for i := range batch {
			wg.Go(func() { errs[i] = renormalize(ctx, batch[i].Values, n, changes) })
		}
		wg.Wait()
		for i, e := range errs {
			if e != nil {
				return fmt.Errorf("%g Hz：%w", batch[i].Hz, e)
			}
		}
		return consume(batch)
	})
}

// ReadSelected lends each batch to consume until it returns.
func (d *Document) ReadSelected(ctx context.Context, entries [][2]int, readers, workers int, target float64, consume func([]Sample) error) error {
	if d.ReferenceError != nil {
		return d.ReferenceError
	}
	n := len(d.Names)
	if len(entries) == 0 {
		return errors.New("未指定矩阵元素")
	}
	for _, p := range entries {
		if p[0] < 1 || p[0] > n || p[1] < 1 || p[1] > n {
			return errors.New("请求的矩阵位置越界")
		}
	}
	batchSize := min(256, (16<<20)/(16*len(entries)))
	if batchSize == 0 {
		return errors.New("单频选定元素超过 16 MiB")
	}
	if target == 0 || target == d.CommonOhms() {
		return d.readBatches(ctx, entries, readers, batchSize, consume)
	}
	return d.transformed(ctx, target, readers, min(workers, batchSize), func(batch []Sample) error {
		for j, sample := range batch {
			values := make([]complex128, len(entries))
			for i, p := range entries {
				values[i] = sample.Values[(p[0]-1)*n+p[1]-1]
			}
			batch[j].Values = values
		}
		return consume(batch)
	})
}

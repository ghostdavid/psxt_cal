package touchstone

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type matrixFormat struct {
	unit             float64
	encoding, layout string
	rowOrder         bool
	frequencies      int
	err              error
}

func (m *matrixFormat) parse(body string) {
	if strings.HasPrefix(body, "#") {
		for _, word := range strings.Fields(strings.ToUpper(body[1:])) {
			switch word {
			case "HZ":
				m.unit = 1
			case "KHZ":
				m.unit = 1e3
			case "MHZ":
				m.unit = 1e6
			case "GHZ":
				m.unit = 1e9
			case "RI", "MA", "DB":
				m.encoding = word
			case "S":
			case "R":
				return
			default:
				m.err = fmt.Errorf("无法识别 S 参数选项 %q", word)
			}
		}
		return
	}
	key, val, _ := strings.Cut(strings.ToUpper(body), "]")
	val = strings.TrimSpace(val)
	switch key {
	case "[MATRIX FORMAT":
		m.layout = val
		if val != "FULL" && val != "LOWER" && val != "UPPER" {
			m.err = fmt.Errorf("不支持矩阵格式 %q", val)
		}
	case "[TWO-PORT DATA ORDER":
		m.rowOrder = val == "12_21"
		if !m.rowOrder && val != "21_12" {
			m.err = fmt.Errorf("不支持双端口顺序 %q", val)
		}
	case "[NUMBER OF FREQUENCIES":
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 {
			m.err = errors.New("频点数声明无效")
		}
		m.frequencies = n
	}
}

func (m matrixFormat) index(n, r, c int) int {
	switch m.layout {
	case "LOWER":
		if r < c {
			r, c = c, r
		}
		return r*(r+1)/2 + c
	case "UPPER":
		if r > c {
			r, c = c, r
		}
		return r*n - r*(r+1)/2 + c
	}
	if n == 2 && !m.rowOrder {
		return c*n + r
	}
	return r*n + c
}

func (m matrixFormat) value(a, b float64) complex128 {
	if m.encoding == "RI" {
		return complex(a, b)
	}
	if m.encoding == "DB" {
		a = math.Pow(10, a/20)
	}
	sin, cos := math.Sincos(math.Remainder(b, 360) * (math.Pi / 180))
	return complex(a*cos, a*sin)
}

type Sample struct {
	Hz     float64
	Values []complex128
}

type block struct {
	numbers  []float64
	lineEnds []int
	end      bool
	err      error
}

// A line belongs to the block containing its first byte, even across a ReadAt boundary.
func (b *block) read(ctx context.Context, f *os.File, start, limit, size int64, first bool) error {
	pos := start
	if !first {
		pos--
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, pos, size-pos), 64<<10)
	if !first {
		for {
			part, err := r.ReadSlice('\n')
			pos += int64(len(part))
			if pos >= limit {
				return nil
			}
			if err == nil {
				break
			}
			if err != bufio.ErrBufferFull {
				return err
			}
		}
	}
	for pos < limit {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := r.ReadSlice('\n')
		pos += int64(len(line))
		if err == bufio.ErrBufferFull {
			wide := bytes.Clone(line)
			for err == bufio.ErrBufferFull {
				if len(wide) > 64<<20 {
					return errors.New("矩阵单行超过 64 MiB")
				}
				line, err = r.ReadSlice('\n')
				pos += int64(len(line))
				wide = append(wide, line...)
			}
			line = wide
		}
		if err == io.EOF && pos < size {
			return io.ErrUnexpectedEOF
		}
		if err != nil && err != io.EOF {
			return err
		}
		line, _, _ = bytes.Cut(line, []byte("!"))
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if line[0] == '[' {
			if strings.EqualFold(string(line), "[End]") || strings.EqualFold(string(line), "[Noise Data]") {
				b.end = true
				return nil
			}
			return fmt.Errorf("网络数据中出现未知声明：%.80s", line)
		}
		for len(line) > 0 {
			i := bytes.IndexAny(line, " \t\r\n")
			if len(b.numbers)%4096 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if i < 0 {
				i = len(line)
			}
			token := line[:i]
			if len(token) > 128 {
				return errors.New("矩阵数值过长")
			}
			v, e := strconv.ParseFloat(string(token), 64)
			if e != nil || math.IsInf(v, 0) || math.IsNaN(v) {
				return fmt.Errorf("无效矩阵数值 %q（字节位置 %d 附近）", token, pos)
			}
			b.numbers = append(b.numbers, v)
			line = bytes.TrimSpace(line[i:])
		}
		b.lineEnds = append(b.lineEnds, len(b.numbers))
	}
	return nil
}

// A nil selection requests full row-major matrices. The consumer borrows the batch.
func (d *Document) readBatches(ctx context.Context, entries [][2]int, threads, batchSize int, consume func([]Sample) error) error {
	m, n := d.format, len(d.Names)
	if m.err != nil {
		return m.err
	}
	if err := d.Unchanged(); err != nil {
		return err
	}
	f, err := os.Open(d.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	width := 1 + 2*n*n
	if m.layout != "FULL" {
		width = 1 + n*(n+1)
	}
	type target struct{ at, slot int }
	targets := make([]target, len(entries))
	for i, p := range entries {
		targets[i] = target{1 + 2*m.index(n, p[0]-1, p[1]-1), i}
	}
	slices.SortFunc(targets, func(a, b target) int { return a.at - b.at })
	batch := make([]Sample, 0, batchSize)
	var points int
	var lastHz float64
	stored := len(entries)
	if entries == nil {
		stored = n * n
	}
	var sample Sample
	var field, next int
	size := d.stamp.Size()
	threads = max(1, threads)
	chunk := min(int64(512<<10), max(int64(4096), (size-d.dataOffset)/int64(threads)))
	var blocks []block
	for start := d.dataOffset; start < size; {
		count := min(threads, int((size-start+chunk-1)/chunk))
		if cap(blocks) < count {
			blocks = make([]block, count)
		}
		var wg sync.WaitGroup
		for i := range count {
			lo := start + int64(i)*chunk
			b := &blocks[i]
			b.numbers = b.numbers[:0]
			b.lineEnds = b.lineEnds[:0]
			b.end = false
			wg.Go(func() { b.err = b.read(ctx, f, lo, min(size, lo+chunk), size, lo == d.dataOffset) })
		}
		wg.Wait()
		for _, b := range blocks[:count] {
			if b.err != nil {
				return b.err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			begin := 0
			for _, end := range b.lineEnds {
				line := b.numbers[begin:end]
				begin = end
				// Only a frequency starts an odd-length line; pairs never straddle lines.
				if (field == 0) != (len(line)%2 == 1) || field+len(line) > width {
					return fmt.Errorf("第 %d 个频点矩阵错位：已有 %d 项，本行 %d 项，含频率应为 %d 项，请检查频率和数值对", points+1, field, len(line), width)
				}
				if field == 0 {
					hz := line[0] * m.unit
					if hz < 0 || math.IsInf(hz, 0) || points > 0 && hz <= lastHz {
						return fmt.Errorf("第 %d 个频点无效或未递增，请检查矩阵宽度与频率", points+1)
					}
					lastHz = hz
					sample = Sample{Hz: hz, Values: make([]complex128, stored)}
					field, next = 1, 0
					line = line[1:]
				}
				if entries == nil {
					for i := 0; i < len(line); i += 2 {
						sample.Values[(field+i)/2] = m.value(line[i], line[i+1])
					}
				} else {
					for next < len(targets) && targets[next].at < field+len(line) {
						i := targets[next].at - field
						sample.Values[targets[next].slot] = m.value(line[i], line[i+1])
						next++
					}
				}
				field += len(line)
				if field == width {
					if entries == nil {
						m.expand(sample.Values, n)
					}
					batch = append(batch, sample)
					points++
					if len(batch) == batchSize {
						if err := consume(batch); err != nil {
							return err
						}
						clear(batch)
						batch = batch[:0]
					}
					field = 0
				}
			}
			if b.end {
				start = size
				break
			}
		}
		start += int64(count) * chunk
	}
	if field != 0 || points == 0 {
		return fmt.Errorf("第 %d 个频点矩阵不完整：含频率共 %d 项，应为 %d 项", points+1, field, width)
	}
	if m.frequencies != 0 && points != m.frequencies {
		return fmt.Errorf("读取到 %d 个频点，声明为 %d 个", points, m.frequencies)
	}
	if len(batch) > 0 {
		if err := consume(batch); err != nil {
			return err
		}
	}
	return d.Unchanged()
}

func (m matrixFormat) expand(s []complex128, n int) {
	if m.layout == "FULL" {
		if n == 2 && !m.rowOrder {
			s[1], s[2] = s[2], s[1]
		}
		return
	}
	// Unpack backwards so the packed prefix survives until its last use.
	for i := n - 1; i >= 0; i-- {
		start, end := 0, i+1
		if m.layout == "UPPER" {
			start, end = i, n
		}
		at := m.index(n, i, start)
		copy(s[i*n+start:i*n+end], s[at:at+end-start])
	}
	for i := range n {
		for j := 0; j < i; j++ {
			a, b := i*n+j, j*n+i
			if m.layout == "UPPER" {
				a, b = b, a
			}
			s[b] = s[a]
		}
	}
}

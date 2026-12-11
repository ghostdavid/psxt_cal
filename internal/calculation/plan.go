package calculation

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

type Mode int

const (
	Single Mode = iota
	Differential
)

type Selection struct {
	Mode               Mode
	Victim, FEXT, NEXT []int
}

type Curve struct {
	Name       string `json:"name"`
	Expression string `json:"expr"`
}

func (s Selection) Validate(n int) error {
	if n < 1 {
		return errors.New("端口数必须大于 0")
	}
	if s.Mode != Single && s.Mode != Differential {
		return errors.New("未知计算模式")
	}
	want := 1
	if s.Mode == Differential {
		want = 2
	}
	if len(s.Victim) != want {
		return fmt.Errorf("Victim 需勾选 %d 个端口", want)
	}
	owners := make(map[int]string, len(s.Victim)+len(s.FEXT)+len(s.NEXT))
	for _, group := range []struct {
		name  string
		ports []int
	}{{"Victim", s.Victim}, {"FEXT", s.FEXT}, {"NEXT", s.NEXT}} {
		if s.Mode == Differential && len(group.ports)%2 != 0 {
			return fmt.Errorf("%s 需勾选偶数个端口，当前为 %d 个", group.name, len(group.ports))
		}
		seen := make(map[int]bool, len(group.ports))
		for _, p := range group.ports {
			if p < 1 || p > n || seen[p] {
				return fmt.Errorf("%s 端口 %d 重复或超出 1–%d 范围", group.name, p, n)
			}
			seen[p] = true
			if owner, ok := owners[p]; ok {
				return fmt.Errorf("端口 %d 不能同时选择为 %s 和 %s", p, owner, group.name)
			}
			owners[p] = group.name
		}
	}
	if len(s.FEXT)+len(s.NEXT) == 0 {
		return errors.New("FEXT 和 NEXT 至少选择一列端口")
	}
	return nil
}

// Consecutive entries form a differential pair. Workers never reorder pairs.
func Build(s Selection, n, threads int) ([]Curve, error) {
	if err := s.Validate(n); err != nil {
		return nil, err
	}
	v := s.Victim
	step := len(v)
	f, near := s.FEXT, s.NEXT
	ports := append(slices.Clone(f), near...)
	terms := make([]string, len(ports)/step)
	workers := min(max(1, threads), len(terms))
	var g sync.WaitGroup
	for k := range workers {
		lo, hi := k*len(terms)/workers, (k+1)*len(terms)/workers
		g.Go(func() {
			for i := lo; i < hi; i++ {
				p := ports[i*step:]
				x := fmt.Sprintf("S1[%d,%d]", v[0], p[0])
				if step == 2 {
					x += fmt.Sprintf("-S1[%d,%d]-S1[%d,%d]+S1[%d,%d]", v[0], p[1], v[1], p[0], v[1], p[1])
				}
				terms[i] = "real(" + x + ")^2+imag(" + x + ")^2"
			}
		})
	}
	g.Wait()
	makePS := func(parts []string) string {
		if len(parts) == 0 {
			return fmt.Sprintf("0*real(S1[%d,%d])", v[0], v[0])
		}
		x := "Sqrt(" + strings.Join(parts, "+") + ")"
		if step == 2 {
			x += "/2"
		}
		return x
	}
	at := len(f) / step
	curves := make([]Curve, 0, 3)
	if len(f) > 0 {
		curves = append(curves, Curve{"PSFEXT", makePS(terms[:at])})
	}
	if len(near) > 0 {
		curves = append(curves, Curve{"PSNEXT", makePS(terms[at:])})
	}
	if len(f) > 0 && len(near) > 0 {
		curves = append(curves, Curve{"PSXT", "Sqrt(real(PSNEXT)^2+imag(PSNEXT)^2+real(PSFEXT)^2+imag(PSFEXT)^2)"})
	}
	return curves, nil
}

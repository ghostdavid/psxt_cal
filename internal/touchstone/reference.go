package touchstone

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type references struct {
	option, ports  []float64
	explicit, hasR bool
}

func ohms(token string) (float64, error) {
	z, err := strconv.ParseFloat(token, 64)
	if err != nil || !(z > 0) || math.IsInf(z, 0) {
		return 0, fmt.Errorf("参考阻抗 %q 无效，需要正实数（Ω）", token)
	}
	return z, nil
}

func (r *references) parse(body string, continuation bool, n int) error {
	if body == "" {
		return nil
	}
	switch body[0] {
	case '#':
		fields := strings.Fields(strings.ToUpper(body[1:]))
		i := slices.Index(fields, "R")
		values := []float64{50}
		if i >= 0 {
			if i+1 == len(fields) {
				return errors.New("R 后缺少参考阻抗")
			}
			r.hasR = true
			values = nil
			for _, tok := range fields[i+1:] {
				z, err := ohms(tok)
				if err != nil {
					return err
				}
				values = append(values, z)
			}
			if len(values) != 1 && len(values) != n {
				return fmt.Errorf("R 声明了 %d 个阻抗，应为 1 或 %d 个", len(values), n)
			}
		}
		if r.option != nil && !slices.Equal(r.option, values) {
			return errors.New("多个选项行的参考阻抗冲突")
		}
		r.option = values
		return nil
	case '[':
		key, rest, _ := strings.Cut(body[1:], "]")
		if !strings.EqualFold(strings.TrimSpace(key), "reference") {
			return nil
		}
		if r.explicit {
			return errors.New("重复的 [Reference] 声明")
		}
		r.explicit = true
		body = rest
	default:
		if !continuation {
			return nil
		}
	}
	for _, tok := range strings.Fields(body) {
		if len(r.ports) >= n {
			return errors.New("[Reference] 阻抗数量超过端口数")
		}
		z, err := ohms(tok)
		if err != nil {
			return err
		}
		r.ports = append(r.ports, z)
	}
	return nil
}

func (r references) resolve(n int) ([]float64, string, error) {
	if r.explicit {
		if len(r.ports) != n {
			return nil, "", fmt.Errorf("[Reference] 声明了 %d 个阻抗，应为 %d 个", len(r.ports), n)
		}
		return r.ports, "[Reference]", nil
	}
	source := "选项行 R"
	if !r.hasR {
		source = "Touchstone 默认"
	}
	if len(r.option) == n {
		return r.option, source, nil
	}
	z := 50.0
	if len(r.option) > 0 {
		z = r.option[0]
	}
	ports := make([]float64, n)
	for i := range ports {
		ports[i] = z
	}
	return ports, source, nil
}

func (d *Document) CommonOhms() float64 {
	if len(d.Reference) == 0 {
		return 0
	}
	z := d.Reference[0]
	for _, v := range d.Reference[1:] {
		if v != z {
			return 0
		}
	}
	return z
}

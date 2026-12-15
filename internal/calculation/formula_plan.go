package calculation

import (
	"fmt"
	"go/ast"
	"go/token"
	"math"
)

type powerTerm struct {
	group int
	eval  expression[float64]
}

type curvePlan struct {
	coupling expression[complex128]
	stride   int
	terms    []powerTerm
	curves   [3]expression[float64]
}

func compileCurves(mode Mode, available [3]bool) (*curvePlan, error) {
	name, text := "单端耦合", 单端耦合
	inputs := map[string]int{"S": 0}
	if mode == Differential {
		name, text = "差分耦合", 差分耦合
		inputs = map[string]int{"Spp": 0, "Spn": 1, "Snp": 2, "Snn": 3}
	}
	c := compiler[complex128]{names: inputs, number: func(x float64) complex128 { return complex(x, 0) }}
	coupling, err := c.parse(name, text)
	if err != nil {
		return nil, err
	}
	p := &curvePlan{coupling: coupling, stride: len(inputs)}
	curves := realCompiler(nil, p.compileSum)
	for i, formula := range [...]Curve{{"PSFEXT", PSFEXT}, {"PSNEXT", PSNEXT}, {"PSXT", PSXT}} {
		if !available[i] {
			continue
		}
		p.curves[i], err = curves.parse(formula.Name, formula.Expression)
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// A sum ranges over one group only: FEXT and NEXT can have different lengths.
func (p *curvePlan) compileSum(node ast.Expr) (expression[float64], error) {
	var far, near bool
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			far = far || id.Name == "FEXT_dB"
			near = near || id.Name == "NEXT_dB"
		}
		return true
	})
	if far == near {
		return nil, fmt.Errorf("每个 psum 内需使用 FEXT_dB、NEXT_dB 中的一种")
	}
	group, name := 0, "FEXT_dB"
	if near {
		group, name = 1, "NEXT_dB"
	}
	i := len(p.terms)
	if isLinearPower(node, name) {
		// Reuse |S|² directly, avoiding a dB round trip and duplicate sums in PSXT.
		for j, term := range p.terms {
			if term.group == group && term.eval == nil {
				return func(sums []float64) float64 { return sums[j] }, nil
			}
		}
		p.terms = append(p.terms, powerTerm{group: group})
	} else {
		eval, err := realCompiler(map[string]int{name: 0}, nil).compile(node)
		if err != nil {
			return nil, err
		}
		p.terms = append(p.terms, powerTerm{group: group, eval: eval})
	}
	return func(sums []float64) float64 { return sums[i] }, nil
}

func isLinearPower(node ast.Expr, name string) bool {
	call, ok := ast.Unparen(node).(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return false
	}
	fn, ok := call.Fun.(*ast.Ident)
	if !ok || fn.Name != "pow" {
		return false
	}
	div, ok := ast.Unparen(call.Args[1]).(*ast.BinaryExpr)
	if !ok || div.Op != token.QUO {
		return false
	}
	isTen := func(x ast.Expr) bool {
		n, ok := ast.Unparen(x).(*ast.BasicLit)
		return ok && n.Value == "10"
	}
	id, ok := ast.Unparen(div.X).(*ast.Ident)
	return ok && id.Name == name && isTen(call.Args[0]) && isTen(div.Y)
}

func (p *curvePlan) evaluate(fext, next []complex128, sums []float64) [3]float64 {
	groups := [2][]complex128{fext, next}
	for i, term := range p.terms {
		var sum float64
		for v := groups[term.group]; len(v) > 0; v = v[p.stride:] {
			z := p.coupling(v[:p.stride])
			power := real(z)*real(z) + imag(z)*imag(z)
			if term.eval != nil {
				power = term.eval([]float64{10 * math.Log10(power)})
			}
			sum += power
		}
		sums[i] = sum
	}
	var db [3]float64
	for i, curve := range p.curves {
		if curve != nil {
			db[i] = curve(sums)
		}
	}
	return db
}

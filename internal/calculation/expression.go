package calculation

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strconv"
)

type number interface{ float64 | complex128 }
type expression[T number] func([]T) T

type compiler[T number] struct {
	number func(float64) T
	names  map[string]int
	call   func(string, []ast.Expr) (expression[T], error)
}

func (c compiler[T]) parse(name, text string) (expression[T], error) {
	var eval expression[T]
	node, err := parser.ParseExpr(text)
	if err == nil {
		eval, err = c.compile(node)
	}
	if err != nil {
		return nil, fmt.Errorf("formulas.go 中的 %s 公式有误：%w", name, err)
	}
	return eval, nil
}

func (c compiler[T]) compile(node ast.Expr) (expression[T], error) {
	switch n := ast.Unparen(node).(type) {
	case *ast.BasicLit:
		if n.Kind == token.INT || n.Kind == token.FLOAT {
			if value, err := strconv.ParseFloat(n.Value, 64); err == nil {
				v := c.number(value)
				return func([]T) T { return v }, nil
			}
		}
	case *ast.Ident:
		i, ok := c.names[n.Name]
		if !ok {
			return nil, fmt.Errorf("此处不能使用 %s", n.Name)
		}
		return func(values []T) T { return values[i] }, nil
	case *ast.UnaryExpr:
		x, err := c.compile(n.X)
		if err != nil || n.Op == token.ADD {
			return x, err
		}
		if n.Op == token.SUB {
			return func(v []T) T { return -x(v) }, nil
		}
	case *ast.BinaryExpr:
		x, err := c.compile(n.X)
		if err != nil {
			return nil, err
		}
		y, err := c.compile(n.Y)
		if err != nil {
			return nil, err
		}
		switch n.Op {
		case token.ADD:
			return func(v []T) T { return x(v) + y(v) }, nil
		case token.SUB:
			return func(v []T) T { return x(v) - y(v) }, nil
		case token.MUL:
			return func(v []T) T { return x(v) * y(v) }, nil
		case token.QUO:
			return func(v []T) T { return x(v) / y(v) }, nil
		}
		return nil, fmt.Errorf("不支持运算符 %s，请用 + - * /，乘方用 pow", n.Op)
	case *ast.CallExpr:
		if fn, ok := n.Fun.(*ast.Ident); ok && c.call != nil && !n.Ellipsis.IsValid() {
			return c.call(fn.Name, n.Args)
		}
	}
	return nil, fmt.Errorf("第 %d 列的表达式不受支持", node.Pos())
}

func realCompiler(names map[string]int, sum func(ast.Expr) (expression[float64], error)) compiler[float64] {
	c := compiler[float64]{number: func(v float64) float64 { return v }, names: names}
	c.call = func(name string, args []ast.Expr) (expression[float64], error) {
		if name == "psum" && len(args) == 1 && sum != nil {
			return sum(args[0])
		}
		if name == "log10" && len(args) == 1 {
			x, err := c.compile(args[0])
			if err != nil {
				return nil, err
			}
			return func(v []float64) float64 { return math.Log10(x(v)) }, nil
		}
		if name == "pow" && len(args) == 2 {
			x, err := c.compile(args[0])
			if err != nil {
				return nil, err
			}
			y, err := c.compile(args[1])
			if err != nil {
				return nil, err
			}
			return func(v []float64) float64 { return math.Pow(x(v), y(v)) }, nil
		}
		return nil, fmt.Errorf("请检查函数 %s 的名称、位置和参数个数", name)
	}
	return c
}

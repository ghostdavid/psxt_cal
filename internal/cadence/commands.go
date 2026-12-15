package cadence

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"psxt_cal/internal/calculation"
)

type request struct {
	ID     uint64        `json:"id"`
	Op     string        `json:"op"`
	Path   string        `json:"path,omitempty"`
	Ports  int           `json:"ports,omitempty"`
	Curves []curveUpdate `json:"curves,omitempty"`
}

type curveUpdate struct {
	Delete string      `json:"delete"`
	Create *expression `json:"create,omitempty"`
}

type expression struct {
	Name    string `json:"NewCurveName"`
	Set     string `json:"CurveSet"`
	Source  string `json:"Source"`
	Formula string `json:"Expression"`
}

var curveOrder = [...]string{"PSFEXT", "PSNEXT", "PSXT"}

func calculationRequest(curves []calculation.Curve) (*request, error) {
	valid := len(curves) == 1 && (curves[0].Name == "PSFEXT" || curves[0].Name == "PSNEXT") ||
		len(curves) == 3 && curves[0].Name == "PSFEXT" && curves[1].Name == "PSNEXT" && curves[2].Name == "PSXT"
	if !valid {
		return nil, errors.New("双列计算须依次生成 PSFEXT、PSNEXT、PSXT，单列计算须生成该列的曲线")
	}
	r := &request{Op: "calculate"}
	for _, name := range curveOrder {
		update := curveUpdate{Delete: name}
		if len(curves) > 0 && curves[0].Name == name {
			if curves[0].Expression == "" {
				return nil, fmt.Errorf("%s 表达式为空", name)
			}
			update.Create = &expression{Name: name, Set: "SZY", Source: "S", Formula: curves[0].Expression}
			curves = curves[1:]
		}
		r.Curves = append(r.Curves, update)
	}
	return r, nil
}

func pythonString(value string) string {
	quoted := strconv.Quote(value)
	return "'" + strings.ReplaceAll(quoted[1:len(quoted)-1], "'", `\'`) + "'"
}

func (r *request) commands() string {
	switch r.Op {
	case "load":
		path := pythonString(r.Path)
		span := pythonString(fmt.Sprintf("1-%d", r.Ports))
		return strings.Join([]string{
			"import curvedb",
			"curvedb.load_curve_files([" + path + "])",
			"network = curvedb.find_network(" + path + ")",
			"network.select_matrix_element({'SubMatrixCols': " + span + ", 'Method': curvedb.MatrixMethod.ADD, 'CurveSet': 'SZY', 'MatrixType': 'SubMatrix', 'SubMatrixRows': " + span + "})",
			"viewMgr = curvedb.get_view_manager()",
			"viewMgr.display_all_curves(False, {'Network': " + path + "})",
		}, "\n")
	case "calculate":
		var b strings.Builder
		b.WriteString("import curvedb\n# 每次调用前核对唯一网络的完整路径\nnetworks = curvedb.get_loaded_networks()\npath = networks[0].file_path_name\nviewMgr = curvedb.get_view_manager()")
		for _, update := range r.Curves {
			fmt.Fprintf(&b, "\ncurvedb.delete_curves({'Curve': [%s]})", pythonString(update.Delete))
			if c := update.Create; c != nil {
				fmt.Fprintf(&b, "\nviewMgr.operate_expression({'NewCurveName': %s, 'CurveSet': %s, 'Source': %s, 'Expression': %s})", pythonString(c.Name), pythonString(c.Set), pythonString(c.Source), pythonString(c.Formula))
			}
		}
		return b.String()
	case "shutdown":
		return "sigrity.exit(False)"
	}
	return ""
}

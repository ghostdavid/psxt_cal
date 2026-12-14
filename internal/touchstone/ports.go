package touchstone

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var suffix = regexp.MustCompile(`(?i)^\.s([0-9]+)p$`)
var ansysPort = regexp.MustCompile(`(?i)^port\s*\[\s*([0-9]+)\s*\]\s*=\s*(.*)$`)
var ansysLead = regexp.MustCompile(`(?i)^port\s*\[`)
var ads = regexp.MustCompile(`(?i)^([0-9]+)\s+port\s+network\s+data\s+from\s+(.+)\s+block$`)
var auxiliary = regexp.MustCompile(`(?i)^(?:port\s+\d+\s*=|GNDNET\b|NETSLIST\b|layout workbench version:|computer host name:|touchstoneformatflag\s*=)`)

const maxPorts = 65535
const maxHeader = 64 << 20

type Document struct {
	Path            string
	Names           []string
	Source          string
	Reference       []float64
	ReferenceSource string
	ReferenceError  error
	stamp           os.FileInfo
	dataOffset      int64
	format          matrixFormat
}

func (d *Document) Unchanged() error {
	info, err := os.Stat(d.Path)
	if err != nil {
		return err
	}
	if !os.SameFile(d.stamp, info) || d.stamp.Size() != info.Size() || !d.stamp.ModTime().Equal(info.ModTime()) {
		return errors.New("文件在读取端口后已改变，请重新加载")
	}
	return nil
}

type header struct {
	n                                    int
	cad, inTable, an, adsSeen, cadHint   bool
	cadNames                             []string
	anNames                              map[int]string
	adsN, tsN                            int
	v2, network, inInfo, refContinuation bool
	mixed                                bool
}

func (h *header) comment(s string) error {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "generated from:") {
		if h.cad {
			return errors.New("重复的 Cadence 主表起始标记")
		}
		h.cad = true
		h.inTable = true
		return nil
	}
	if h.inTable {
		k := len(h.cadNames) + 1
		if s != "" && !strings.HasPrefix(s, ".") && !strings.HasPrefix(s, `"`) && !auxiliary.MatchString(s) && (strings.Contains(s, "::") || strings.Trim(s, "0123456789") == "") {
			left, _, ok := strings.Cut(s, "::")
			if s != strconv.Itoa(k) && (!ok || strings.TrimSpace(left) == "" || strings.Count(s, "::") != 1) {
				return fmt.Errorf("Cadence 主表第 %d 行名称或占位编号不明确", k)
			}
			if k > h.n {
				return fmt.Errorf("Cadence 主表超过后缀声明的 %d 个端口", h.n)
			}
			h.cadNames = append(h.cadNames, s)
			return nil
		}
		h.inTable = false
	}
	if strings.HasPrefix(low, ".diffchannels") || strings.HasPrefix(low, "layout workbench version:") || strings.HasPrefix(low, "touchstoneformatflag") || auxiliary.MatchString(s) && strings.HasPrefix(low, "port ") {
		h.cadHint = true
	}
	if low == "terminal data exported" || strings.HasPrefix(low, "touchstone file exported from hfss") || strings.HasPrefix(low, "touchstone file exported from ansys") || strings.HasPrefix(low, "touchstone file exported from circuit") {
		h.an = true
	}
	if ansysLead.MatchString(s) {
		h.an = true
		m := ansysPort.FindStringSubmatch(s)
		if m == nil || strings.TrimSpace(m[2]) == "" {
			return errors.New("Ansys Port[k] 映射格式无效或名称为空")
		}
		k, err := strconv.Atoi(m[1])
		if err != nil || k < 1 || k > h.n {
			return fmt.Errorf("Ansys Port[%s] 超出 1–%d", m[1], h.n)
		}
		if _, dup := h.anNames[k]; dup {
			return fmt.Errorf("Ansys Port[%d] 重复", k)
		}
		h.anNames[k] = strings.TrimSpace(m[2])
		return nil
	}
	if m := ads.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if h.adsSeen || err != nil || n != h.n {
			return fmt.Errorf("ADS 网络声明 %s 与后缀 %d 不一致或声明重复", m[1], h.n)
		}
		h.adsN = n
		h.adsSeen = true
	}
	return nil
}

func (h *header) keyword(s string) error {
	key, val, ok := strings.Cut(s, "]")
	if !ok {
		return errors.New("Touchstone 结构声明缺少 ]")
	}
	key = strings.ToLower(strings.TrimSpace(key[1:]))
	val = strings.TrimSpace(val)
	h.refContinuation = false
	switch key {
	case "version":
		h.v2 = true
	case "number of ports":
		n, err := strconv.Atoi(val)
		if err != nil || n != h.n {
			return fmt.Errorf("[Number of Ports] %s 与后缀 %d 不一致", val, h.n)
		}
		h.tsN = n
		h.v2 = true
	case "network data":
		if h.network {
			return errors.New("重复的 [Network Data]")
		}
		h.network = true
		h.v2 = true
	case "noise data", "end":
		return errors.New("没有可加载的 S 参数网络频点")
	case "mixed-mode order":
		h.mixed = true
	case "begin information":
		h.inInfo = true
	case "end information":
		h.inInfo = false
	case "reference":
		h.v2 = true
		h.refContinuation = true
	}
	return nil
}

func (h *header) resolve() ([]string, string, error) {
	if h.mixed {
		return nil, "", errors.New("输入包含 [Mixed-Mode Order]；本工具的 S1 行列公式需要原始单端矩阵")
	}
	if (h.cad || h.cadHint) && (h.an || h.adsSeen) || h.an && h.adsSeen {
		return nil, "", errors.New("端口抬头来源冲突，不混用不同厂商的编号")
	}
	if h.cad || h.cadHint {
		if !h.cad || len(h.cadNames) != h.n {
			return nil, "", fmt.Errorf("Cadence 主表 %d 行，后缀为 %d 端口；请检查端口注释", len(h.cadNames), h.n)
		}
		return h.cadNames, "Cadence 主表（按行序）", nil
	}
	names := make([]string, h.n)
	if h.an {
		for i := range names {
			name, ok := h.anNames[i+1]
			if !ok {
				return nil, "", fmt.Errorf("Ansys 映射缺少 Port[%d]，不补造名称", i+1)
			}
			names[i] = name
		}
		return names, "Ansys Port[k]（按矩阵编号）", nil
	}
	for i := range names {
		names[i] = strconv.Itoa(i + 1)
	}
	source := "无物理端口注释，按后缀列出数字端口"
	if h.adsSeen {
		source = "ADS 网络声明与后缀一致；列标签不是物理端口名，按编号显示"
	} else if h.tsN != 0 {
		source = "[Number of Ports] 与后缀一致，按编号显示"
	}
	return names, source, nil
}

func Read(ctx context.Context, path string) (*Document, error) {
	d, err := ReadPorts(ctx, path)
	if err == nil && d.ReferenceError != nil {
		return nil, d.ReferenceError
	}
	return d, err
}

// The host imports the original network. Reference errors only block local calculation.
func ReadPorts(ctx context.Context, path string) (*Document, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	m := suffix.FindStringSubmatch(filepath.Ext(path))
	if m == nil {
		return nil, errors.New("请选择 .sNp 格式的 S 参数文件")
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 || n > maxPorts {
		return nil, fmt.Errorf("后缀端口数需在 1–%d 范围内", maxPorts)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("不是普通 S 参数文件")
	}
	r := bufio.NewReaderSize(f, 64<<10)
	if b, _ := r.Peek(3); string(b) == "\xef\xbb\xbf" {
		r.Discard(3)
	}
	h := header{n: n, anNames: make(map[int]string)}
	format := matrixFormat{unit: 1e9, encoding: "MA", layout: "FULL"}
	var refs references
	var refErr error
	var offset int64
	used := 0
	for line := 1; ; line++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for {
			b, e := r.Peek(1)
			if e != nil {
				if e == io.EOF {
					return nil, errors.New("文件中无网络频点")
				}
				return nil, e
			}
			if b[0] != ' ' && b[0] != '\t' {
				break
			}
			r.Discard(1)
			used++
			if used > maxHeader {
				return nil, errors.New("文件抬头超过 64 MiB")
			}
		}
		lead, _ := r.Peek(1)
		ch := lead[0]
		if !strings.ContainsRune("!#[\r\n", rune(ch)) && !h.inInfo && !(h.v2 && !h.network && h.refContinuation) {
			if h.v2 && !h.network {
				return nil, fmt.Errorf("第 %d 行前缺少 [Network Data]", line)
			}
			pos, e := f.Seek(0, io.SeekCurrent)
			if e != nil {
				return nil, e
			}
			offset = pos - int64(r.Buffered())
			var token []byte
			for len(token) <= 128 {
				v, e := r.ReadByte()
				if e != nil && e != io.EOF {
					return nil, e
				}
				if e == io.EOF || strings.ContainsRune(" \t\r\n!", rune(v)) {
					break
				}
				token = append(token, v)
			}
			v, e := strconv.ParseFloat(string(token), 64)
			if e != nil || len(token) > 128 || math.IsInf(v, 0) || math.IsNaN(v) {
				return nil, fmt.Errorf("第 %d 行无法识别网络频率", line)
			}
			break
		}
		var buf []byte
		for {
			frag, e := r.ReadSlice('\n')
			used += len(frag)
			if used > maxHeader {
				return nil, errors.New("文件抬头超过 64 MiB")
			}
			buf = append(buf, frag...)
			if e == bufio.ErrBufferFull {
				continue
			}
			if e != nil && e != io.EOF {
				return nil, e
			}
			break
		}
		s := strings.TrimSpace(string(buf))
		if !utf8.ValidString(s) {
			return nil, fmt.Errorf("第 %d 行不是 UTF-8 编码的注释", line)
		}
		if h.inInfo && !strings.EqualFold(s, "[End Information]") {
			continue
		}
		if strings.HasPrefix(s, "!") {
			err = h.comment(s[1:])
		} else {
			h.inTable = false
			body, _, _ := strings.Cut(s, "!")
			body = strings.TrimSpace(body)
			if refErr == nil {
				if e := refs.parse(body, h.refContinuation, n); e != nil {
					refErr = fmt.Errorf("第 %d 行：%w", line, e)
				}
			}
			format.parse(body)
			switch {
			case strings.HasPrefix(body, "["):
				err = h.keyword(body)
			case strings.HasPrefix(body, "#"):
				for _, w := range strings.Fields(strings.ToUpper(body[1:])) {
					if w == "Y" || w == "Z" || w == "H" || w == "G" {
						return nil, fmt.Errorf("第 %d 行声明的是 %s 参数而不是 S 参数", line, w)
					}
				}
			}
		}
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", line, err)
		}
	}
	names, source, err := h.resolve()
	if err != nil {
		return nil, err
	}
	d := &Document{Path: path, Names: names, Source: source, ReferenceError: refErr, stamp: st, dataOffset: offset, format: format}
	if refErr == nil {
		d.Reference, d.ReferenceSource, d.ReferenceError = refs.resolve(n)
	}
	if err = d.Unchanged(); err != nil {
		return nil, err
	}
	return d, nil
}

package cadence

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

type Options struct{ Exe, EntryDir string }

func ValidExe(path string) error {
	if filepath.IsAbs(path) && strings.EqualFold(filepath.Ext(path), ".exe") {
		if f, e := os.Stat(path); e == nil && f.Mode().IsRegular() {
			return nil
		}
	}
	return errors.New("未找到 Cadence 执行程序，请在「全局设置」选择支持 -py 和 curvedb 的 Cadence EXE")
}

func DefaultExe() string {
	root := strings.Trim(strings.TrimSpace(os.Getenv("SIGRITY_EDA_DIR")), `"`)
	if root != "" {
		p := filepath.Join(root, "tools", "bin", "Clarity3DLayout.exe")
		if ValidExe(p) == nil {
			return p
		}
	}
	var roots []string
	if pf := os.Getenv("ProgramFiles"); filepath.IsAbs(pf) {
		roots = append(roots, filepath.Join(pf, "Cadence"))
	}
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		u, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(u) == windows.DRIVE_FIXED {
			roots = append(roots, filepath.Join(root, "Cadence"))
		}
	}
	var candidates []string
	for _, r := range roots {
		entries, _ := os.ReadDir(r)
		for _, ent := range entries {
			if ent.IsDir() && strings.HasPrefix(strings.ToLower(ent.Name()), "sigrity") {
				p := filepath.Join(r, ent.Name(), "tools", "bin", "Clarity3DLayout.exe")
				if ValidExe(p) == nil {
					candidates = append(candidates, p)
				}
			}
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	slices.SortStableFunc(candidates, func(a, b string) int { return slices.Compare(versionParts(b), versionParts(a)) })
	return candidates[0]
}

var versionDigits = regexp.MustCompile(`[0-9]+`)

func versionParts(path string) []int {
	product := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
	var v []int
	for _, s := range versionDigits.FindAllString(product, -1) {
		n, _ := strconv.Atoi(s)
		v = append(v, n)
	}
	return v
}

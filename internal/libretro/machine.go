package libretro

import (
	"archive/zip"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// cpuNames are the labels of the cpu_type core option's values and of
// DOS.YML's cpu_type values.
var cpuNames = map[string]string{
	"auto": "Auto", "386": "386", "386_slow": "386", "386_prefetch": "386",
	"486_slow": "486", "pentium_slow": "Pentium", "pentium_mmx": "Pentium MMX",
	"generic_386": "386", "generic_486": "486", "generic_pentium": "Pentium", "generic_pentium_mmx": "Pentium MMX",
}

// machineText is the CPU and RAM of the run for the status bar: the core
// options, with the DOS.YML at the root of the content archive over them
// (DOSBox Pure applies it at startup). A parent's DOS.YML is not read.
func machineText(content string, opts map[string]string) string {
	cpu, mem := opts["dosbox_pure_cpu_type"], opts["dosbox_pure_memory_size"]
	if cpu == "" {
		cpu = "auto"
	}
	memMB := 16
	switch n, err := strconv.Atoi(mem); {
	case mem == "none":
		memMB = 0
	case err == nil:
		memMB = n
	}
	if strings.EqualFold(filepath.Ext(content), ".dosz") {
		for _, l := range dosYML(content) {
			k, v, ok := strings.Cut(l, ":")
			v = strings.TrimSpace(v)
			switch {
			case !ok:
			case strings.TrimSpace(k) == "cpu_type":
				cpu = v
			case strings.TrimSpace(k) == "mem_size":
				if kb, err := strconv.Atoi(v); err == nil {
					memMB = kb / 1024
				}
			}
		}
	}
	name, ok := cpuNames[cpu]
	if !ok {
		name = cpu
	}
	ram := strconv.Itoa(memMB) + " MB"
	return name + " · " + ram
}

// dosYML is the lines of DOS.YML in the root of the archive at path; none
// if it has none or cannot be read.
func dosYML(path string) []string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "DOS.YML") || f.UncompressedSize64 > 1<<20 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
		if err != nil {
			return nil
		}
		return strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n")
	}
	return nil
}

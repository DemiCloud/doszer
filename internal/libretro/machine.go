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
// (DOSBox Pure applies it at startup); parents' DOS.YML come first, the
// child's over them.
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
		for _, l := range dosYMLChain(content) {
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

// dosYMLChain is the DOS.YML lines of the archive at path and of its parents
// (zero-byte root `<name>.parent` entries, resolved in the archive's
// directory, drive_zip.cpp zipDriveImpl), the oldest parent's first.
func dosYMLChain(path string) []string {
	var out []string
	seen := map[string]bool{}
	for depth := 0; path != "" && depth < 16 && !seen[path]; depth++ {
		seen[path] = true
		out = append(dosYML(path), out...)
		path = parentOf(path)
	}
	return out
}

// parentOf is the parent archive of the one at path, or "".
func parentOf(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		name, ok := strings.CutSuffix(f.Name, ".parent")
		if ok && f.UncompressedSize64 == 0 && name != "" && !strings.ContainsAny(name, `/\`) {
			return filepath.Join(filepath.Dir(path), name)
		}
	}
	return ""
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

// archNames are the labels of the core's CPU architecture values
// (include/cpu.h CPU_ARCHTYPE_*); 0xff is CPU_ARCHTYPE_MIXED, what cpu_type
// auto sets (CPUID reports a 486DX, cpu.cpp CPU_CPUID); the status bar shows
// that instead of "Auto".
var archNames = map[int]string{0x30: "386", 0x35: "386", 0x40: "486", 0x45: "486", 0x50: "Pentium", 0x55: "Pentium MMX", 0xff: "486DX (mixed)"}

// actualMachine parses the core's doszer_machine text ("cpu=45 pages=4096
// cycles=3000 auto") into the CPU label and RAM in MB.
func actualMachine(s string) (cpu string, mb int, ok bool) {
	var arch, pages int
	for _, f := range strings.Fields(s) {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "cpu":
			n, err := strconv.ParseInt(v, 16, 32)
			if err != nil {
				return "", 0, false
			}
			arch = int(n)
		case "pages":
			n, err := strconv.Atoi(v)
			if err != nil {
				return "", 0, false
			}
			pages = n
		}
	}
	cpu, found := archNames[arch]
	if !found {
		cpu = "CPU " + strconv.FormatInt(int64(arch), 16)
	}
	return cpu, pages / 256, true
}

// ramMatches reports whether the configured RAM label ("16 MB") is what the
// core runs. Memory "none" (0 MB) runs 16 MB with XMS and EMS off
// (dosbox_pure_libretro.cpp, memsize is "16" when memory_size is not above 0).
func ramMatches(cfg string, mb int) bool {
	return cfg == strconv.Itoa(mb)+" MB" || (cfg == "0 MB" && mb == 16)
}

// machineField is the status bar's CPU and RAM: what the core reports when
// it can (a patched core), marked when it differs from the configuration;
// otherwise the configuration.
func (h *host) machineField() string {
	if core.machineInfo == nil {
		return h.status.machine
	}
	var buf [96]byte
	if core.machineInfo(&buf[0], uintptr(len(buf))) <= 0 {
		return h.status.machine
	}
	cpu, mb, ok := actualMachine(goString(&buf[0]))
	if !ok {
		return h.status.machine
	}
	got := cpu + " · " + strconv.Itoa(mb) + " MB"
	cfgCPU, cfgRAM, _ := strings.Cut(h.status.machine, " · ")
	cpuDiff := cfgCPU != "Auto" && cfgCPU != cpu
	if cpuDiff || !ramMatches(cfgRAM, mb) {
		return got + " ≠ " + h.status.machine
	}
	return got
}

package manifest

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Machine is [machine] (spec §5.12): DOS.YML hardware settings by key, as
// the TOML decoder gives them (int64, bool, string). Keys beginning with
// extensionPrefix are ignored.
type Machine map[string]any

// machineKind is what a [machine] key takes.
type machineKind int

const (
	kindEnum      machineKind = iota // one of values
	kindInt                          // an integer, at least min
	kindIntKB                        // a positive multiple of 1024
	kindBool                         // true or false
	kindHex                          // a string of hexadecimal digits
	kindBoolOrStr                    // true, false, or a name
)

// MachineKey is one [machine] key: §5.12's table, in its order, which is
// also DOS.YML's line order (§6.8.3). Values per DOSBox Pure 1.0 Preview
// 8's DOSYMLLoader (dosbox_pure_run.h, ProcessKey, ParseCPU).
type MachineKey struct {
	Name   string
	kind   machineKind
	min    int64
	values []string
	// Default is what DOSBox Pure uses when the key is unset (its core
	// option's default, core_options.h); "" when it depends or is not fixed.
	Default string
}

var MachineKeys = []MachineKey{
	{Name: "cpu_type", kind: kindEnum, Default: "auto", values: []string{"auto", "generic_386", "generic_486", "generic_pentium", "generic_pentium_mmx"}},
	{Name: "cpu_cycles", kind: kindInt, min: 100},
	{Name: "cpu_hz", kind: kindInt, min: 500},
	{Name: "cpu_year", kind: kindInt, min: 1970},
	{Name: "cpu_max_cycles", kind: kindInt, min: 100},
	{Name: "cpu_max_hz", kind: kindInt, min: 500},
	{Name: "cpu_max_year", kind: kindInt, min: 1970},
	{Name: "mem_size", kind: kindIntKB, Default: "16384"},
	{Name: "mem_xms", kind: kindBool, Default: "true"},
	{Name: "mem_ems", kind: kindBool, Default: "true"},
	{Name: "mem_umb", kind: kindBool},
	{Name: "mem_doslimit", kind: kindInt, min: 1},
	{Name: "video_card", kind: kindEnum, Default: "generic_svga", values: []string{"generic_svga", "generic_hercules", "generic_cga", "generic_ega", "generic_vga", "generic_tandy", "generic_pcjr", "tandy", "pcjr", "svga_s3_trio", "svga_tseng_et3000", "svga_tseng_et4000", "svga_paradise_pvga1a"}},
	{Name: "video_memory", kind: kindIntKB, Default: "2048"},
	{Name: "video_voodoo", kind: kindEnum, Default: "v1_8mb", values: []string{"v1_8mb", "v1_4mb", "none"}},
	{Name: "video_cga_composite", kind: kindBool},
	{Name: "sound_card", kind: kindEnum, Default: "sb16", values: []string{"sb16", "sb1", "sb2", "sbpro1", "sbpro2", "gameblaster", "none"}},
	{Name: "sound_port", kind: kindHex},
	{Name: "sound_irq", kind: kindInt},
	{Name: "sound_dma", kind: kindInt},
	{Name: "sound_hdma", kind: kindInt},
	{Name: "sound_midi", kind: kindBoolOrStr},
	{Name: "sound_mt32", kind: kindBoolOrStr},
	{Name: "sound_sc55", kind: kindBoolOrStr},
	{Name: "sound_gus", kind: kindBool, Default: "false"},
	{Name: "sound_tandy", kind: kindBool},
	{Name: "volume_sb", kind: kindInt},
	{Name: "volume_midi", kind: kindInt},
	{Name: "volume_adlib", kind: kindInt},
	{Name: "volume_speaker", kind: kindInt},
	{Name: "volume_cdrom", kind: kindInt},
	{Name: "volume_other", kind: kindInt},
}

// machineKeyNames are MachineKeys' names, for the key schema.
func machineKeyNames() []string {
	names := make([]string, len(MachineKeys))
	for i, k := range MachineKeys {
		names[i] = k.Name
	}
	return names
}

// Sets reports whether [machine] sets a DOS.YML key, which §6.8.3
// replaces in a build's own DOS.YML; the build's other keys are kept.
func (mc Machine) Sets(key string) bool {
	if strings.HasPrefix(key, extensionPrefix) {
		return false
	}
	_, ok := mc[key]
	return ok
}

// Validate checks [machine]'s values (§11), all errors together.
func (mc Machine) Validate() error {
	return errors.Join(mc.validate()...)
}

// validate checks [machine]'s values (§11).
func (mc Machine) validate() []error {
	var errs []error
	speeds := 0
	for _, k := range MachineKeys {
		v, ok := mc[k.Name]
		if !ok {
			continue
		}
		if strings.HasPrefix(k.Name, "cpu_") && k.kind == kindInt {
			speeds++
		}
		if err := k.check(v); err != nil {
			errs = append(errs, fmt.Errorf("machine.%s: %w", k.Name, err))
		}
	}
	if speeds > 1 {
		errs = append(errs, fmt.Errorf("machine: at most one of cpu_cycles, cpu_hz, cpu_year, cpu_max_cycles, cpu_max_hz, cpu_max_year"))
	}
	return errs
}

func (k MachineKey) check(v any) error {
	switch k.kind {
	case kindEnum:
		s, ok := v.(string)
		if !ok || !slices.Contains(k.values, s) {
			return fmt.Errorf("must be one of %s", strings.Join(k.values, ", "))
		}
	case kindInt:
		n, ok := v.(int64)
		if !ok || n < k.min {
			return fmt.Errorf("must be an integer, at least %d", k.min)
		}
	case kindIntKB:
		n, ok := v.(int64)
		if !ok || n <= 0 || n%1024 != 0 {
			return fmt.Errorf("must be a positive multiple of 1024 (KB)")
		}
	case kindBool:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("must be true or false")
		}
	case kindHex:
		s, ok := v.(string)
		if _, err := strconv.ParseUint(s, 16, 16); !ok || err != nil {
			return fmt.Errorf("must be a string of hexadecimal digits, e.g. \"220\"")
		}
	case kindBoolOrStr:
		switch x := v.(type) {
		case bool:
		case string:
			if err := ymlString(x); err != nil {
				return err
			}
		default:
			return fmt.Errorf("must be true, false or a name")
		}
	}
	return nil
}

// ymlString checks a string DOS.YML can hold as a value: no control
// characters, no " #" (a comment), no spaces at either end (trimmed).
func ymlString(s string) error {
	switch {
	case s == "":
		return fmt.Errorf("must not be empty")
	case strings.TrimSpace(s) != s:
		return fmt.Errorf("must not begin or end with a space")
	case strings.Contains(s, " #"):
		return fmt.Errorf(`must not contain " #"`)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("must not contain control characters")
		}
	}
	return nil
}

// YMLLines returns [machine]'s DOS.YML lines (§6.8.3), without line
// endings, in MachineKeys' order. mc must have been validated.
func (mc Machine) YMLLines() []string {
	var lines []string
	for _, k := range MachineKeys {
		v, ok := mc[k.Name]
		if !ok {
			continue
		}
		var s string
		switch x := v.(type) {
		case int64:
			s = strconv.FormatInt(x, 10)
		case bool:
			s = strconv.FormatBool(x)
		case string:
			s = x
		}
		lines = append(lines, k.Name+": "+s)
	}
	return lines
}

// MachineValue converts a DOS.YML value to what [machine] key takes
// (int64, bool or string) and checks it (§5.12); an error for a key that
// isn't one of §5.12's or a value it can't take.
func MachineValue(key, val string) (any, error) {
	for _, k := range MachineKeys {
		if k.Name != key {
			continue
		}
		var v any = val
		switch k.kind {
		case kindInt, kindIntKB:
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("machine.%s: %q is not an integer", key, val)
			}
			v = n
		case kindBool:
			b, err := strconv.ParseBool(val)
			if err != nil {
				return nil, fmt.Errorf("machine.%s: %q is not true or false", key, val)
			}
			v = b
		case kindBoolOrStr:
			if b, err := strconv.ParseBool(val); err == nil {
				v = b
			}
		}
		if err := k.check(v); err != nil {
			return nil, fmt.Errorf("machine.%s: %w", key, err)
		}
		return v, nil
	}
	return nil, fmt.Errorf("%s: not a [machine] key", key)
}

// MachineFromYML reads the [machine] keys out of DOS.YML's text; lines that
// are not a valid key and value are skipped.
func MachineFromYML(data []byte) Machine {
	mc := Machine{}
	for _, l := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		if val, err := MachineValue(strings.TrimSpace(k), strings.TrimSpace(v)); err == nil {
			mc[strings.TrimSpace(k)] = val
		}
	}
	return mc
}

// DefaultLines returns the DOS.YML lines of the keys mc leaves unset that
// have a fixed DOSBox Pure default, in MachineKeys' order.
func (mc Machine) DefaultLines() []string {
	var lines []string
	for _, k := range MachineKeys {
		if _, ok := mc[k.Name]; !ok && k.Default != "" {
			lines = append(lines, k.Name+": "+k.Default)
		}
	}
	return lines
}

// MachineSetting is one resolved VM setting for display.
type MachineSetting struct {
	Label, Value string
	// Source is "Manual" (set in [machine]), "Auto" (cpu_type auto) or
	// "Default" (DOSBox Pure's default for an unset key).
	Source string
}

var machineLabels = map[string]string{
	"cpu_type": "CPU Type", "cpu_cycles": "CPU Cycles", "cpu_hz": "CPU Speed", "cpu_year": "CPU Year",
	"cpu_max_cycles": "CPU Max Cycles", "cpu_max_hz": "CPU Max Speed", "cpu_max_year": "CPU Max Year",
	"mem_size": "Memory", "mem_xms": "XMS", "mem_ems": "EMS", "mem_umb": "UMB", "mem_doslimit": "DOS Memory Limit",
	"video_card": "Video Card", "video_memory": "Video Memory", "video_voodoo": "3dfx Voodoo", "video_cga_composite": "CGA Composite",
	"sound_card": "Sound Card", "sound_port": "Sound Port", "sound_irq": "Sound IRQ", "sound_dma": "Sound DMA", "sound_hdma": "Sound High DMA",
	"sound_midi": "MIDI", "sound_mt32": "MT-32", "sound_sc55": "SC-55", "sound_gus": "Gravis Ultrasound", "sound_tandy": "Tandy Sound",
	"volume_sb": "Volume SB", "volume_midi": "Volume MIDI", "volume_adlib": "Volume AdLib", "volume_speaker": "Volume Speaker",
	"volume_cdrom": "Volume CD", "volume_other": "Volume Other",
}

var machineCPU = map[string]string{
	"generic_386": "386", "generic_486": "486", "generic_pentium": "Pentium", "generic_pentium_mmx": "Pentium MMX",
	// auto sets DOSBox's mixed architecture, which CPUID reports as a 486DX
	// (src/cpu/cpu.cpp, CPU_ARCHTYPE_MIXED, CPU_CPUID).
	"auto": "486DX (mixed)",
}

// Settings returns the VM settings as they will be: every key mc sets
// (Manual) and every unset key with a fixed DOSBox Pure default (Default),
// in MachineKeys' order, with values spelled out (cpu_type auto is what it
// resolves to, sizes in MB). mc must have been validated.
func (mc Machine) Settings() []MachineSetting { return mc.SettingsWith(nil) }

// SettingsWith is Settings with the keys of yml (an archive's DOS.YML,
// MachineFromYML) that mc leaves unset shown as "DOS.YML": what a runtime's
// [machine] put there (§13.3).
func (mc Machine) SettingsWith(yml Machine) []MachineSetting {
	var out []MachineSetting
	for _, k := range MachineKeys {
		v, set := mc[k.Name]
		src := "Manual"
		if !set {
			v, set = yml[k.Name]
			src = "DOS.YML"
		}
		var s string
		switch {
		case set:
			s = machineString(v)
		case k.Default != "":
			s = k.Default
			src = "Default"
		default:
			continue
		}
		switch k.Name {
		case "cpu_type":
			if s == "auto" {
				src = "Auto"
			}
			s = machineCPU[s]
		case "mem_size", "video_memory":
			if kb, err := strconv.Atoi(s); err == nil {
				s = fmt.Sprintf("%d MB", kb/1024)
			}
		case "video_voodoo":
			s = map[string]string{"v1_8mb": "Voodoo 1, 8 MB", "v1_4mb": "Voodoo 1, 4 MB", "none": "None"}[s]
		case "sound_card":
			s = strings.ToUpper(s)
			if s == "NONE" {
				s = "None"
			}
		case "video_card":
			s = strings.NewReplacer("generic_", "", "svga_", "", "_", " ").Replace(s)
		}
		switch s {
		case "true":
			s = "On"
		case "false":
			s = "Off"
		}
		out = append(out, MachineSetting{machineLabels[k.Name], s, src})
	}
	return out
}

func machineString(v any) string {
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

package gui

import "strings"

// Play (advanced): core options for one run as controls. Each control
// left on Default is not passed; the rest become `run --option` flags, so
// the command line can do the same.

type advChoice struct{ value, label string }

// advOption is a core option with a fixed set of values (dropdown).
type advOption struct {
	key, label string
	choices    []advChoice // after "Default"
}

// Values from DOSBox Pure's core_options.h (1.0 Preview 8).
var advOptions = []advOption{
	{"cpu_core", "CPU core", []advChoice{{"auto", "Auto"}, {"dynamic", "Dynamic"}, {"normal", "Normal"}, {"simple", "Simple"}}},
	{"cpu_type", "CPU type", []advChoice{{"auto", "Auto"}, {"386", "386"}, {"386_slow", "386 (slow)"}, {"386_prefetch", "386 (prefetch)"}, {"486_slow", "486 (slow)"}, {"pentium_slow", "Pentium (slow)"}, {"pentium_mmx", "Pentium MMX"}}},
	{"memory_size", "Memory", []advChoice{{"none", "None (no EMS/XMS)"}, {"4", "4 MB"}, {"8", "8 MB"}, {"16", "16 MB"}, {"24", "24 MB"}, {"32", "32 MB"}, {"48", "48 MB"}, {"64", "64 MB"}, {"96", "96 MB"}, {"128", "128 MB"}, {"224", "224 MB"}, {"256", "256 MB"}, {"512", "512 MB"}, {"1024", "1024 MB"}}},
	{"machine", "Graphics", []advChoice{{"svga", "SVGA"}, {"vga", "VGA"}, {"ega", "EGA"}, {"cga", "CGA"}, {"tandy", "Tandy"}, {"hercules", "Hercules"}, {"pcjr", "PCjr"}}},
}

type advDialog struct {
	path   string
	sel    []int // per advOptions: 0 Default, else index+1 into choices
	cycles field // open value: auto, max, or a number
	diag   bool
	flush  bool // diag_flush
	nolink bool // diag_nolink
	ivt    bool // diag_ivt
	fresh  bool // no saves
	trace  bool // Cork's call tracer: run --trace
}

func (a *app) playAdvanced(path string) {
	d := &advDialog{path: path, sel: make([]int, len(advOptions))}
	d.cycles.placeholder = "Default"
	a.padv, a.focus = d, nil
}

// flags are the `run` flags for the controls changed from Default.
func (d *advDialog) flags() []string {
	var out []string
	for i, o := range advOptions {
		if d.sel[i] > 0 {
			out = append(out, "--option", o.key+"="+o.choices[d.sel[i]-1].value)
		}
	}
	if c := strings.TrimSpace(d.cycles.text); c != "" {
		out = append(out, "--option", "cycles="+c)
	}
	if d.diag {
		out = append(out, "--option", "diag=true")
	}
	if d.flush {
		out = append(out, "--option", "diag_flush=true")
	}
	if d.nolink {
		out = append(out, "--option", "diag_nolink=true")
	}
	if d.ivt {
		out = append(out, "--option", "diag_ivt=true")
	}
	if d.trace {
		out = append(out, "--trace")
	}
	return out
}

func (a *app) advRun() {
	d := a.padv
	a.padv, a.focus = nil, nil
	a.playWith(d.path, d.fresh, d.flags())
}

func (a *app) advKey(sc int32, ctrl bool) {
	if a.focus != nil && sc != scEscape && sc != scReturn && a.focus.key(sc, ctrl) {
		return
	}
	switch sc {
	case scEscape:
		if a.focus != nil {
			a.focus = nil
		} else {
			a.padv = nil
		}
	case scReturn, scKPEnter:
		a.advRun()
	}
}

func (a *app) drawPlayAdv() {
	d := a.padv
	if d == nil {
		return
	}
	a.layer = layerModal
	defer func() { a.layer = layerPage }()
	a.fill(0, 0, a.w, a.h, rgba{0, 0, 0, 170})
	a.onClick(0, 0, a.w, a.h, func(bool) { a.focus = nil })
	w := min(a.w-a.px(40), a.px(460))
	h := min(a.h-a.px(40), a.px(float64(150+44*(len(advOptions)+2)+36+144)))
	x, y := (a.w-w)/2, (a.h-h)/2
	a.round(x-a.px(1), y-a.px(1), w+a.px(2), h+a.px(2), a.px(14), colLine)
	a.round(x, y, w, h, a.px(14), colPopup)
	a.onClick(x, y, w, h, func(bool) { a.focus = nil })
	p := a.px(24)
	a.text("Play (advanced)", x+p, y+p, 17, true, colText)
	fx := x + p + a.px(110)
	ry := y + p + a.px(48)
	for i, o := range advOptions {
		a.text(o.label, x+p, ry+a.px(7), 13, false, colText)
		items := []string{"Default"}
		for _, c := range o.choices {
			items = append(items, c.label)
		}
		label := items[d.sel[i]] + " ▼"
		dx, dy, cur, idx := fx, ry, d.sel[i], i
		a.button(label, dx, dy, btnNormal, func() {
			a.openPopup(dx, dy, max(a.buttonW(label), a.px(160)), items, cur, func(j int) { d.sel[idx] = j; a.focus = nil })
		})
		ry += a.px(44)
	}
	a.text("Cycles", x+p, ry+a.px(7), 13, false, colText)
	a.drawField(&d.cycles, fx, ry, x+w-p-fx)
	ry += a.px(44)
	a.checkbox(x+p, ry, d.fresh, "Without saves", func() { d.fresh = !d.fresh })
	ry += a.px(36)
	a.checkbox(x+p, ry, d.trace, "Trace runtime calls (kept in the run's logs)", func() { d.trace = !d.trace })
	ry += a.px(36)
	a.checkbox(x+p, ry, d.diag, "Log core events", func() { d.diag = !d.diag })
	ry += a.px(36)
	a.checkbox(x+p, ry, d.flush, "Flush code cache on paging", func() { d.flush = !d.flush })
	ry += a.px(36)
	a.checkbox(x+p, ry, d.nolink, "No block linking", func() { d.nolink = !d.nolink })
	ry += a.px(36)
	a.checkbox(x+p, ry, d.ivt, "Log writes to the vector table", func() { d.ivt = !d.ivt })
	by := y + h - p - a.px(32)
	bx := x + w - p - a.buttonW("Play")
	a.button("Play", bx, by, btnAccent, a.advRun)
	bx -= a.buttonW("Cancel") + a.px(8)
	a.button("Cancel", bx, by, btnNormal, func() { a.padv, a.focus = nil, nil })
}

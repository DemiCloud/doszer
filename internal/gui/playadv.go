package gui

import (
	"strings"

	"github.com/DemiCloud/DemiGlass/ui"
)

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
	sel    []int    // per advOptions: 0 Default, else index+1 into choices
	cycles ui.Field // open value: auto, max, or a number
	diag   bool
	flush  bool // diag_flush
	nolink bool // diag_nolink
	ivt    bool // diag_ivt
	fresh  bool // no saves
	trace  bool // Cork's call tracer: run --trace
	m      *pageModal
}

func (a *app) playAdvanced(path string) {
	d := &advDialog{path: path, sel: make([]int, len(advOptions))}
	d.cycles.Placeholder = "Default"
	a.padv = d
	d.m = &pageModal{
		title: "Play (advanced)",
		size:  ui.Size{W: 412, H: int32(44*(len(advOptions)+1) + 36*6)},
		draw:  a.drawPlayAdv,
		event: a.advEvent,
		buttons: []ui.DialogButton{
			{Label: "Cancel", Cancel: true},
			{Label: "Play", Default: true, Do: a.advRun},
		},
		onClose: func() {
			if a.padv == d {
				a.padv = nil
			}
		},
	}
	a.openModal(d.m)
}

// flags are the `run` flags for the controls changed from Default.
func (d *advDialog) flags() []string {
	var out []string
	for i, o := range advOptions {
		if d.sel[i] > 0 {
			out = append(out, "--option", o.key+"="+o.choices[d.sel[i]-1].value)
		}
	}
	if c := strings.TrimSpace(d.cycles.Text); c != "" {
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
	if d == nil {
		return
	}
	a.padv = nil
	d.m.close()
	a.playWith(d.path, d.fresh, d.flags())
}

// advEvent is the dialog's Esc: it leaves the field before it closes.
func (a *app) advEvent(e ui.Event) bool {
	if e.Kind == ui.EventKey && e.Key == scEscape && a.focused() != nil {
		a.focusOn(nil)
		return true
	}
	return false
}

func (a *app) drawPlayAdv(c *ui.Canvas, r ui.Rect) {
	d := a.padv
	if d == nil {
		return
	}
	x, w := r.X, r.W
	fx := x + a.px(110)
	ry := r.Y
	for i, o := range advOptions {
		a.text(o.label, x, ry+a.px(7), 13, false, colText)
		items := []string{"Default"}
		for _, c := range o.choices {
			items = append(items, c.label)
		}
		label := items[d.sel[i]] + " ▼"
		dx, dy, cur, idx := fx, ry, d.sel[i], i
		c.Button(label, dx, dy, ui.ButtonNormal, func() {
			a.openPopup(dx, dy, max(a.buttonW(label), a.px(160)), items, cur, func(j int) { d.sel[idx] = j; a.focusOn(nil) })
		})
		ry += a.px(44)
	}
	a.text("Cycles", x, ry+a.px(7), 13, false, colText)
	c.Field(&d.cycles, fx, ry, x+w-fx)
	ry += a.px(44)
	c.Checkbox(x, ry, d.fresh, "Without saves", func() { d.fresh = !d.fresh })
	ry += a.px(36)
	c.Checkbox(x, ry, d.trace, "Trace runtime calls (kept in the run's logs)", func() { d.trace = !d.trace })
	ry += a.px(36)
	c.Checkbox(x, ry, d.diag, "Log core events", func() { d.diag = !d.diag })
	ry += a.px(36)
	c.Checkbox(x, ry, d.flush, "Flush code cache on paging", func() { d.flush = !d.flush })
	ry += a.px(36)
	c.Checkbox(x, ry, d.nolink, "No block linking", func() { d.nolink = !d.nolink })
	ry += a.px(36)
	c.Checkbox(x, ry, d.ivt, "Log writes to the vector table", func() { d.ivt = !d.ivt })
}

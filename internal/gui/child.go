package gui

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/DemiCloud/DemiGlass/ui"
	"github.com/DemiCloud/doszer/internal/start"
)

// childDialog is Create child's form: a game over a parent, starting one
// of its programs (`doszer child`).
type childDialog struct {
	parent, parentName string
	cands              []start.Candidate
	choice             int
	name               ui.Field
	named              bool // the name was typed, not suggested
	m                  *pageModal
}

// openChild opens Create child for the parent at p.
func (a *app) openChild(p, name string) {
	cs, err := start.ParentCandidates(p)
	if err != nil {
		a.alert("Create child", err.Error())
		return
	}
	if len(cs) == 0 {
		a.alert("No programs", filepath.Base(p)+" has no program to start.")
		return
	}
	c := &childDialog{parent: p, parentName: name, cands: cs}
	c.name.Set(programName(cs[0].Path))
	c.name.OnChange = func() { c.named = true }
	a.child = c
	c.m = &pageModal{
		title: "Create a child of " + name,
		size:  ui.Size{W: 672, H: 130},
		draw:  a.drawChild,
		buttons: []ui.DialogButton{
			{Label: "Cancel", Cancel: true},
			{Label: "Create", Default: true, Keep: true, Do: a.createChild},
		},
		onClose: func() {
			if a.child == c {
				a.child = nil
			}
		},
	}
	a.openModal(c.m)
	a.focusOn(&c.name)
}

// closeChild closes Create child.
func (a *app) closeChild() {
	if c := a.child; c != nil {
		a.child = nil
		c.m.close()
	}
}

// programName suggests a game's name from its program: JEZZBALL.EXE is
// Jezzball.
func programName(p string) string {
	base := strings.TrimSuffix(path.Base(p), path.Ext(p))
	r := []rune(strings.ToLower(base))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

func (c *childDialog) output() string {
	return filepath.Join(filepath.Dir(c.parent), safeName(c.name.Text)+".dosz")
}

func (a *app) createChild() {
	c := a.child
	if c == nil {
		return
	}
	name := strings.TrimSpace(c.name.Text)
	if safeName(name) == "" {
		return
	}
	out := c.output()
	args := []string{"child", "--name", name}
	if _, err := os.Stat(out); err == nil {
		args = append(args, "-f")
	}
	args = append(args, c.parent, c.cands[c.choice].Path, out)
	a.closeChild()
	a.runDoszer("Create "+name, args, func(err error) {
		if err == nil {
			a.selectAfterScan = out
			a.rescan()
		}
	})
}

func (a *app) drawChild(cv *ui.Canvas, r ui.Rect) {
	c := a.child
	if c == nil {
		return
	}
	x, w := r.X, r.W
	fx := x + a.px(120)
	fw := x + w - fx
	ry := r.Y
	row := func(label string) { a.text(label, x, ry+a.px(7), 13, false, colText) }

	row("Program")
	items := make([]string, len(c.cands))
	for i, cand := range c.cands {
		items[i] = strings.ReplaceAll(cand.Path, "/", `\`) + "\t" + cand.Target
	}
	label := strings.ReplaceAll(c.cands[c.choice].Path, "/", `\`) + " ▼"
	dx, dy := fx, ry // the closure keeps these; the buttons below have their own
	cv.Button(label, dx, dy, ui.ButtonNormal, func() {
		a.openPopup(dx, dy, max(a.buttonW(label), a.px(320)), items, c.choice, func(i int) {
			c.choice = i
			if !c.named {
				c.name.Set(programName(c.cands[i].Path))
			}
		})
	})
	ry += a.px(44)

	row("Name")
	cv.Field(&c.name, fx, ry, fw)
	ry += a.px(36)
	out := c.output()
	if _, err := os.Stat(out); err == nil && safeName(c.name.Text) != "" {
		a.text(a.ellipsize("Replaces "+filepath.Base(out), fw, 12, false), fx, ry, 12, false, colShell)
	} else {
		a.text(a.ellipsize(filepath.Base(out), fw, 12, false), fx, ry, 12, false, colFaint)
	}
}

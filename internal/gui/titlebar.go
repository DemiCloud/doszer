package gui

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/DemiCloud/doszer/internal/sdl"
)

// The title bar: on Windows the window is borderless and the menu bar is
// its title row, as in Ryujinx - doszer's icon (its name and version when
// hovered), the menus, the game running, and the window's own minimize,
// maximize and close buttons. Windows still moves, snaps, maximizes on a
// double click and resizes the window: the hit test (titleHit) tells it
// which parts of the row drag and which edges resize.

// titleSpans are the menu bar's interactive parts, in output pixels, for
// titleHit, which runs from the event pump: up to menusEnd (icon and
// menus) and from buttonsStart (the window buttons).
type titleSpans struct {
	menusEnd, buttonsStart, height atomic.Int32
}

// appIcon is doszer's icon as a texture, made once.
func (a *app) appIcon() *texture {
	if a.aboutTex == nil {
		if img, err := png.Decode(bytes.NewReader(aboutIcon)); err == nil {
			b := img.Bounds()
			n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
			a.aboutTex = a.upload(n, true)
		}
	}
	return a.aboutTex
}

// titleButtonW is a window button's width.
func (a *app) titleButtonW() int32 { return a.px(46) }

// drawTitleIcon draws doszer's icon at the menu bar's start and returns
// where the menus begin.
func (a *app) drawTitleIcon() int32 {
	mh := a.menuH()
	s := a.px(18)
	x, y := a.px(10), (mh-s)/2
	if t := a.appIcon(); t != nil {
		a.image(t, x, y, s)
	}
	a.tooltip(x-a.px(4), 0, s+a.px(8), mh, "doszer "+a.o.Version)
	return x + s + a.px(10)
}

// drawTitleRest draws, after the menus (ending at menusEnd), the game
// running and the window buttons, and records the spans titleHit uses.
func (a *app) drawTitleRest(menusEnd int32) {
	mh := a.menuH()
	bw := a.titleButtonW()
	bx := a.w - 3*bw
	a.title.menusEnd.Store(menusEnd)
	a.title.buttonsStart.Store(bx)
	a.title.height.Store(mh)

	if a.running != "" {
		name := strings.TrimSuffix(filepath.Base(a.running), filepath.Ext(a.running))
		s := a.ellipsize(name, bx-menusEnd-a.px(40), 13, false)
		tw := a.textWidth(s, 13, false)
		tx := max(menusEnd+a.px(20), (a.w-tw)/2)
		a.text(s, tx, (mh-a.lineHeight(13, false))/2, 13, false, colMuted)
	}

	maximized := sdl.GetWindowFlags(a.win)&sdl.WindowMaximized != 0
	cy := mh / 2
	prev := a.layer
	a.layer = layerWindow
	defer func() { a.layer = prev }()
	for i := 0; i < 3; i++ {
		x := bx + int32(i)*bw
		hover := a.hovered(x, 0, bw, mh)
		if hover {
			c := colCardHover
			if i == 2 {
				c = rgba{196, 43, 28, 255} // close: red, as Windows draws it
			}
			a.fill(x, 0, bw, mh, c)
		}
		cx, g := x+bw/2, a.px(5)
		line := max(a.px(1), 1)
		switch i {
		case 0: // minimize
			a.fill(cx-g, cy, 2*g, line, colText)
			a.onClick(x, 0, bw, mh, func(bool) { sdl.MinimizeWindow(a.win) })
		case 1: // maximize or restore
			if maximized {
				a.outline(cx-g+a.px(2), cy-g-a.px(1), 2*g-a.px(2), 2*g-a.px(2), 0, line, colText, colMenuBar)
				a.outline(cx-g, cy-g+a.px(1), 2*g-a.px(2), 2*g-a.px(2), 0, line, colText, colMenuBar)
			} else {
				a.outline(cx-g, cy-g, 2*g, 2*g, 0, line, colText, colMenuBar)
			}
			a.onClick(x, 0, bw, mh, func(bool) {
				if sdl.GetWindowFlags(a.win)&sdl.WindowMaximized != 0 {
					sdl.RestoreWindow(a.win)
				} else {
					sdl.MaximizeWindow(a.win)
				}
			})
		case 2: // close
			for k := -g; k <= g; k++ {
				a.fill(cx+k, cy+k, line, line, colText)
				a.fill(cx+k, cy-k, line, line, colText)
			}
			a.onClick(x, 0, bw, mh, func(bool) { a.quit = true })
		}
	}
}

// tooltip shows text by the mouse while it is over x, y, w, h: what a
// short label doesn't say. Drawn last, over everything (drawTooltip).
func (a *app) tooltip(x, y, w, h int32, text string) {
	if a.hovered(x, y, w, h) {
		a.tip = text
	}
}

// drawTooltip draws the tooltip set this frame below and right of the
// mouse, kept inside the window.
func (a *app) drawTooltip() {
	if a.tip == "" {
		return
	}
	tw := a.textWidth(a.tip, 12, false) + a.px(16)
	th := a.lineHeight(12, false) + a.px(10)
	x := min(a.mx+a.px(12), a.w-tw-a.px(4))
	y := a.my + a.px(18)
	if y+th > a.h {
		y = a.my - th - a.px(6)
	}
	a.round(x-a.px(1), y-a.px(1), tw+a.px(2), th+a.px(2), a.px(5), colLine)
	a.round(x, y, tw, th, a.px(5), colPopup)
	a.text(a.tip, x+a.px(8), y+a.px(5), 12, false, colText)
	a.tip = ""
}

// titleHit is the borderless window's hit test (window coordinates): its
// edges resize it unless maximized; the title row drags it, but for the
// icon, menus and buttons; the rest is content.
func (a *app) titleHit(x, y int32) int {
	var ww, wh int32
	sdl.GetWindowSize(a.win, &ww, &wh)
	if sdl.GetWindowFlags(a.win)&sdl.WindowMaximized == 0 {
		const e = 5
		left, right, top, bottom := x < e, x >= ww-e, y < e, y >= wh-e
		switch {
		case top && left:
			return sdl.HitResizeTopLeft
		case top && right:
			return sdl.HitResizeTopRight
		case bottom && left:
			return sdl.HitResizeBottomLeft
		case bottom && right:
			return sdl.HitResizeBottomRight
		case top:
			return sdl.HitResizeTop
		case bottom:
			return sdl.HitResizeBottom
		case left:
			return sdl.HitResizeLeft
		case right:
			return sdl.HitResizeRight
		}
	}
	px, py := int32(float64(x)*a.ratio), int32(float64(y)*a.ratio)
	if py < a.title.height.Load() && px >= a.title.menusEnd.Load() && px < a.title.buttonsStart.Load() {
		return sdl.HitDraggable
	}
	return sdl.HitNormal
}

package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

const (
	anchorCenter = "center"
	anchorLeft   = "left"
	anchorRight  = "right"
)

var lyricsAnchors = []struct {
	id    string
	label string
}{
	{anchorCenter, "Anchor Center"},
	{anchorRight, "Anchor Right"},
	{anchorLeft, "Anchor Left"},
}

type lyricsTheme struct {
	id    string
	name  string
	color style.Color
}

var lyricsThemes = []lyricsTheme{
	{"gold", "Sunset Gold", style.RGB(255, 184, 0)},   // NetEase Gold #FFB800
	{"cyan", "Aurora Cyan", style.RGB(0, 226, 255)},   // Aurora Cyan #00E2FF
	{"red", "Vibrant Red", style.RGB(255, 75, 75)},    // Vibrant Red #FF4B4B
	{"green", "Fresh Green", style.RGB(38, 222, 129)}, // Fresh Green #26DE81
	{"pink", "Sakura Pink", style.RGB(255, 107, 129)}, // Sakura Pink #FF6B81
	{"white", "Pure White", style.RGB(255, 255, 255)}, // Pure White #FFFFFF
}

type fontOption struct {
	id     string
	label  string
	family string
}

var lyricsFonts = []fontOption{
	{"default", "Default (consistent with client)", ""},
	{"yahei", "Microsoft YaHei", "Microsoft YaHei, PingFang SC, sans-serif"},
	{"pingfang", "PingFang SC", "PingFang SC, Hiragino Sans GB, sans-serif"},
	{"simhei", "SimHei", "SimHei, STHeiti, sans-serif"},
	{"kaiti", "KaiTi", "KaiTi, STKaiti, serif"},
	{"simsun", "SimSun", "SimSun, STSong, serif"},
	{"harmony", "HarmonyOS Sans", "HarmonyOS Sans SC, sans-serif"},
}

var lyricsFontSizes = []struct {
	size  float32
	label string
}{
	{24, "Compact (24px)"},
	{28, "Medium (28px)"},
	{32, "Standard (32px)"},
	{38, "Large (38px)"},
	{44, "Extra Large (44px)"},
}

func getLyricsColor(id string) style.Color {
	for _, t := range lyricsThemes {
		if t.id == id {
			return t.color
		}
	}
	return style.RGB(255, 184, 0)
}

func getFontFamily(id string) string {
	for _, f := range lyricsFonts {
		if f.id == id {
			return f.family
		}
	}
	return ""
}

// desktopLyrics represents the floating desktop lyrics window.
type desktopLyrics struct {
	a   *app
	win *mygo.Window

	w, h           float32
	anchorMode     string
	anchorRightGap float32
	anchorLeftGap  float32
	centerX        float32
	screenY        float32

	locked       bool
	mouseInside  bool
	overUnlock   bool
	toolbarHover bool

	rev             *ui.Signal[int]
	visibleSig      *ui.Signal[bool]
	lockedSig       *ui.Signal[bool]
	mouseInsideSig  *ui.Signal[bool]
	overUnlockSig   *ui.Signal[bool]
	toolbarHoverSig *ui.Signal[bool]
	lyricTick       *ui.Signal[int]
	hoverTick       *ui.Signal[int]
	posSig          *ui.Signal[time.Duration]

	updatingBounds  bool
	ignoreMoveUntil time.Time
	expectedBounds  mygo.Rectangle
	saveTimer       *time.Timer

	targetW float32
	targetH float32
}

func (d *desktopLyrics) init() {
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
	if d.visibleSig == nil {
		d.visibleSig = ui.NewSignal(false)
	}
	if d.lockedSig == nil {
		d.lockedSig = ui.NewSignal(d.locked)
	}
	if d.mouseInsideSig == nil {
		d.mouseInsideSig = ui.NewSignal(d.mouseInside)
	}
	if d.overUnlockSig == nil {
		d.overUnlockSig = ui.NewSignal(d.overUnlock)
	}
	if d.toolbarHoverSig == nil {
		d.toolbarHoverSig = ui.NewSignal(d.toolbarHover)
	}
	if d.lyricTick == nil {
		d.lyricTick = ui.NewSignal(0)
	}
	if d.hoverTick == nil {
		d.hoverTick = ui.NewSignal(0)
	}
	if d.posSig == nil {
		d.posSig = ui.NewSignal(time.Duration(0))
	}
}

func displayWorkArea(disp mygo.Display) mygo.Rectangle {
	area := disp.WorkArea
	if area.Width <= 0 || area.Height <= 0 {
		area = disp.Bounds
	}
	if area.Width <= 0 || area.Height <= 0 {
		area = mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}
	}
	return area
}

func clampFloat(v, minV, maxV float32) float32 {
	if maxV < minV {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// classifyDragAnchor determines the anchor mode and gap from a manually dragged window bounds.
// Near the right or left screen edge (within 180px), it locks to that edge so shrinking/growing
// lyrics stay pinned flush against the edge instead of drifting toward the center.
func classifyDragAnchor(area, b mygo.Rectangle, edgeSnapThreshold float32) (mode string, rightGap, leftGap, centerX float32) {
	lGap := float32(b.X - area.X)
	rGap := float32(area.X+area.Width) - float32(b.X+b.Width)

	if rGap <= edgeSnapThreshold && rGap < lGap {
		return anchorRight, max(0, rGap), 0, float32(b.X) + float32(b.Width)/2
	}
	if lGap <= edgeSnapThreshold && lGap <= rGap {
		return anchorLeft, 0, max(0, lGap), float32(b.X) + float32(b.Width)/2
	}
	return anchorCenter, 0, 0, float32(b.X) + float32(b.Width)/2
}

// computeLyricsMaxWidth computes the maximum window width allowed from the current anchor
// before reaching the opposite edge of the work area.
func computeLyricsMaxWidth(area mygo.Rectangle, anchor string, rightGap, leftGap, minWinW float32) float32 {
	var maxW float32
	switch anchor {
	case anchorRight:
		gap := clampFloat(rightGap, 0, float32(area.Width)/2)
		rightEdge := float32(area.X+area.Width) - gap
		maxW = rightEdge - float32(area.X+8)
	case anchorLeft:
		gap := clampFloat(leftGap, 0, float32(area.Width)/2)
		leftEdge := float32(area.X) + gap
		maxW = float32(area.X+area.Width-8) - leftEdge
	default:
		maxW = float32(area.Width - 16)
	}
	if float32(area.Width-16) < minWinW {
		return float32(max(100, area.Width-8))
	}
	if maxW < minWinW {
		return minWinW
	}
	return maxW
}

// computeLyricsOrigin calculates the window's top-left X, Y coordinates according to its anchor mode.
func computeLyricsOrigin(area mygo.Rectangle, anchor string, rightGap, leftGap, centerX, screenY, targetW, targetH float32) (int, int) {
	var x float32
	switch anchor {
	case anchorRight:
		rightEdge := float32(area.X+area.Width) - max(0, rightGap)
		x = rightEdge - targetW
	case anchorLeft:
		x = float32(area.X) + max(0, leftGap)
	default:
		if centerX <= 0 {
			centerX = float32(area.X) + float32(area.Width)/2
		}
		x = centerX - targetW/2
	}

	newX := int(math.Round(float64(x)))
	newY := int(math.Round(float64(screenY)))

	minX := area.X + 4
	maxX := area.X + area.Width - 4 - int(targetW)
	if maxX < minX {
		maxX = minX
	}
	if newX > maxX {
		newX = maxX
	}
	if newX < minX {
		newX = minX
	}

	minY := area.Y + 4
	maxY := area.Y + area.Height - 4 - int(targetH)
	if maxY < minY {
		maxY = minY
	}
	if newY > maxY {
		newY = maxY
	}
	if newY < minY {
		newY = minY
	}

	return newX, newY
}

func newDesktopLyrics(a *app) *desktopLyrics {
	d := &desktopLyrics{a: a}
	d.init()

	disp := mygo.Screen.PrimaryDisplay()
	area := displayWorkArea(disp)
	defaultW := 220
	defaultH := 120
	d.w = float32(defaultW)
	d.h = float32(defaultH)
	d.centerX = float32(area.X + area.Width/2)
	d.screenY = float32(area.Y + area.Height - defaultH - 70)
	d.anchorMode = anchorCenter

	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           Tf("%s Desktop Lyrics", mygo.App.Name()),
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		BackgroundColor: "transparent",
		AlwaysOnTop:     true,
		DisableShadow:   true,
		DisableResize:   true,
		SkipTaskbar:     true,
		StateKey:        "desktop-lyrics",
		X:               int(d.centerX - d.w/2),
		Y:               int(d.screenY),
		Width:           int(d.w),
		Height:          int(d.h),
		Content:         ui.View(d.view),
	})

	initB := d.win.Bounds()
	if initB.Width > 0 && initB.Height > 0 {
		disp = mygo.Screen.DisplayMatching(initB)
		area = displayWorkArea(disp)
		d.screenY = float32(initB.Y)
		d.w = float32(initB.Width)
		d.h = float32(initB.Height)
	}

	if a.settings.DesktopLyricsAnchor != "" {
		d.anchorMode = a.settings.DesktopLyricsAnchor
		d.anchorRightGap = a.settings.DesktopLyricsRightGap
		d.anchorLeftGap = a.settings.DesktopLyricsLeftGap
		d.centerX = a.settings.DesktopLyricsCenterX
		if d.anchorMode == anchorCenter && d.centerX <= 0 {
			if initB.Width > 0 {
				d.centerX = float32(initB.X) + float32(initB.Width)/2
			} else {
				d.centerX = float32(area.X + area.Width/2)
			}
		}
	} else if initB.Width > 0 {
		// Migrate legacy window-state position: if it sat in the right/left edge zone,
		// anchor cleanly to the edge so lyrics never drift away after long lines.
		mode, _, _, cx := classifyDragAnchor(area, initB, 200)
		d.anchorMode = mode
		switch mode {
		case anchorRight:
			d.anchorRightGap = 8
		case anchorLeft:
			d.anchorLeftGap = 8
		default:
			d.centerX = cx
		}
		a.settings.DesktopLyricsAnchor = d.anchorMode
		a.settings.DesktopLyricsRightGap = d.anchorRightGap
		a.settings.DesktopLyricsLeftGap = d.anchorLeftGap
		a.settings.DesktopLyricsCenterX = d.centerX
		a.settings.save()
	}

	d.expectedBounds = initB
	removeWindowBorder(d.win.NativeHandle())

	d.win.OnShow(func() {
		removeWindowBorder(d.win.NativeHandle())
	})

	d.win.OnMove(func() {
		b := d.win.Bounds()
		if b.Width <= 0 || d.isProgrammaticMove(b) {
			return
		}
		d.updateAnchorFromDrag(b)
	})

	d.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.setDesktopLyrics(false)
		}
	})

	if a.settings.DesktopLyrics {
		removeWindowBorder(d.win.NativeHandle())
		d.visibleSig.Set(true)
		d.win.ShowInactive()
		d.applyLock(a.settings.DesktopLyricsLocked)
	}

	return d
}

func (d *desktopLyrics) effectiveAnchor() string {
	switch d.anchorMode {
	case anchorRight, anchorLeft, anchorCenter:
		return d.anchorMode
	default:
		return anchorCenter
	}
}

func (d *desktopLyrics) isProgrammaticMove(b mygo.Rectangle) bool {
	if d.updatingBounds {
		return true
	}
	if time.Now().Before(d.ignoreMoveUntil) {
		dx := math.Abs(float64(b.X - d.expectedBounds.X))
		dy := math.Abs(float64(b.Y - d.expectedBounds.Y))
		if dx <= 4 && dy <= 4 {
			return true
		}
		if b.Width != int(math.Round(float64(d.w))) || b.Height != int(math.Round(float64(d.h))) {
			return true
		}
	}
	return false
}

func (d *desktopLyrics) updateAnchorFromDrag(b mygo.Rectangle) {
	disp := mygo.Screen.DisplayMatching(b)
	area := displayWorkArea(disp)
	mode, rGap, lGap, cx := classifyDragAnchor(area, b, 160)

	d.anchorMode = mode
	d.anchorRightGap = rGap
	d.anchorLeftGap = lGap
	d.centerX = cx
	d.screenY = float32(b.Y)
	d.expectedBounds = b
	d.scheduleSaveAnchor()
}

func (d *desktopLyrics) scheduleSaveAnchor() {
	if d.saveTimer != nil {
		d.saveTimer.Stop()
	}
	mode := d.anchorMode
	rGap := d.anchorRightGap
	lGap := d.anchorLeftGap
	cx := d.centerX
	d.saveTimer = time.AfterFunc(350*time.Millisecond, func() {
		if d.a != nil {
			d.a.post(func() {
				d.a.settings.DesktopLyricsAnchor = mode
				d.a.settings.DesktopLyricsRightGap = rGap
				d.a.settings.DesktopLyricsLeftGap = lGap
				d.a.settings.DesktopLyricsCenterX = cx
				d.a.settings.save()
			})
		}
	})
}

func (d *desktopLyrics) show() {
	d.init()
	d.visibleSig.Set(true)
	bump(d.lyricTick)
	bump(d.hoverTick)
	if d.win != nil {
		removeWindowBorder(d.win.NativeHandle())
		d.win.ShowInactive()
		d.applyLock(d.a.settings.DesktopLyricsLocked)
	}
	d.redraw()
}

func (d *desktopLyrics) hide() {
	d.init()
	d.visibleSig.Set(false)
	d.mouseInside, d.overUnlock, d.toolbarHover = false, false, false
	d.mouseInsideSig.Set(false)
	d.overUnlockSig.Set(false)
	d.toolbarHoverSig.Set(false)
	if d.win != nil {
		d.win.Hide()
	}
}

func (d *desktopLyrics) applyLock(locked bool) {
	d.init()
	d.locked = locked
	d.mouseInside = false
	d.overUnlock = false
	d.toolbarHover = false
	d.lockedSig.Set(locked)
	d.mouseInsideSig.Set(false)
	d.overUnlockSig.Set(false)
	d.toolbarHoverSig.Set(false)
	if d.win != nil {
		d.win.SetIgnoreMouseEvents(locked)
	}
	bump(d.hoverTick)
	d.redraw()
}

func (d *desktopLyrics) redraw() {
	d.init()
	if d.win != nil && d.win.IsVisible() {
		bump(d.rev)
	}
}

type desktopLyricsLayoutKey struct {
	rev       int
	settings  int
	trackKey  string
	lyricsRev int
	cur       int
	locked    bool
	inside    bool
	hover     bool
}

func (d *desktopLyrics) view() {
	c := ui.Current()
	d.init()
	c.SetThemes(appThemes())
	c.Root().Style(style.Background(style.Transparent))
	a := d.a
	pl := a.pl
	a.watchPlaybackClock()

	// Schedule position ticks only while visible and playing.
	ui.Effect(func() {
		if !d.visibleSig.Get() {
			return
		}
		a.ps.playing.Get()
		a.ps.lyricsRev.Get()
		a.ps.track.Get()
		a.ps.seekRev.Get()
		d.lyricTick.Get()

		pos := pl.Position()
		d.posSig.Set(pos)
		if !pl.Playing() {
			return
		}
		lines, _ := pl.Lyrics()
		cur := -1
		if len(lines) > 0 {
			cur = lyrics.Index(lines, pos)
		}
		var wait time.Duration
		if cur >= 0 && cur < len(lines) && len(lines[cur].Words) > 0 {
			wait = 40 * time.Millisecond
		} else if cur+1 < len(lines) {
			wait = max(30*time.Millisecond, lines[cur+1].At-pos+20*time.Millisecond)
		} else {
			return
		}
		cancel := c.After(wait, func() {
			bump(d.lyricTick)
		})
		ui.OnCleanup(cancel)
	})

	// Cursor hover polling: when locked (click-through), detect pointer entry so
	// the unlock button becomes clickable; when unlocked, track pointer exit.
	ui.Effect(func() {
		if !d.visibleSig.Get() || d.win == nil || !d.win.IsVisible() {
			return
		}
		locked := d.lockedSig.Get()
		hovering := d.toolbarHoverSig.Get()
		d.hoverTick.Get()

		b := d.win.Bounds()
		pt := mygo.Screen.CursorScreenPoint()
		inside := pt.X >= b.X && pt.X < b.X+b.Width && pt.Y >= b.Y && pt.Y < b.Y+b.Height
		if locked {
			anchor := d.effectiveAnchor()
			btnW, btnH := min(max(100, b.Width-16), 132), 36
			var btnX int
			switch anchor {
			case anchorRight:
				btnX = b.X + b.Width - 12 - btnW
			case anchorLeft:
				btnX = b.X + 12
			default:
				btnX = b.X + (b.Width-btnW)/2
			}
			btnY := b.Y + 2
			overBtn := inside && pt.X >= btnX && pt.X <= btnX+btnW && pt.Y >= btnY && pt.Y <= btnY+btnH
			if inside != d.mouseInside {
				d.mouseInside = inside
				d.mouseInsideSig.Set(inside)
			}
			if overBtn != d.overUnlock {
				d.overUnlock = overBtn
				d.overUnlockSig.Set(overBtn)
				d.win.SetIgnoreMouseEvents(!overBtn)
			}
			cancel := c.After(60*time.Millisecond, func() {
				bump(d.hoverTick)
			})
			ui.OnCleanup(cancel)
			return
		}

		if inside != d.toolbarHover {
			d.toolbarHover = inside
			d.toolbarHoverSig.Set(inside)
		}
		if inside || hovering {
			cancel := c.After(80*time.Millisecond, func() {
				bump(d.hoverTick)
			})
			ui.OnCleanup(cancel)
		}
	})

	layoutKey := ui.NewMemo(func() desktopLyricsLayoutKey {
		tr := a.ps.track.Get()
		trackKey := ""
		if tr != nil {
			trackKey = tr.Source + "\x00" + tr.ID
		}
		lines, _ := pl.Lyrics()
		cur := -1
		if len(lines) > 0 {
			cur = lyrics.Index(lines, d.posSig.Get())
		}
		locked := a.settings.DesktopLyricsLocked
		a.settingsRev.Get()
		return desktopLyricsLayoutKey{
			rev:       d.rev.Get(),
			settings:  a.settingsRev.Get(),
			trackKey:  trackKey,
			lyricsRev: a.ps.lyricsRev.Get(),
			cur:       cur,
			locked:    locked,
			inside:    d.mouseInsideSig.Get(),
			hover:     d.toolbarHoverSig.Get(),
		}
	})

	ui.DynamicOn(layoutKey.Get, func(lk desktopLyricsLayoutKey) {
		tr := pl.Current()
		lines, _ := pl.Lyrics()
		cur := lk.cur

		// Line 1: Current singing line
		line1Text := ""
		var currentWords []lyrics.Word
		if cur >= 0 && cur < len(lines) {
			line1Text = lines[cur].Text
			currentWords = lines[cur].Words
		} else if tr != nil {
			line1Text = tr.Name
		} else {
			line1Text = mygo.App.Name()
		}

		// Line 2: Translation or next upcoming line
		line2Text := ""
		if cur >= 0 && cur < len(lines) {
			if lines[cur].Translation != "" {
				line2Text = lines[cur].Translation
			} else if cur+1 < len(lines) {
				line2Text = lines[cur+1].Text
			}
		} else if tr != nil {
			line2Text = tr.ArtistNames()
		}

		locked := a.settings.DesktopLyricsLocked
		fontSize := a.desktopLyricsFontSize()
		fontFamily := getFontFamily(a.settings.DesktopLyricsFont)
		activeColor := getLyricsColor(a.settings.DesktopLyricsColor)
		secondaryColor := style.RGBA(255, 255, 255, 0.78)
		anchor := d.effectiveAnchor()

		b := d.win.Bounds()
		disp := mygo.Screen.DisplayMatching(b)
		area := displayWorkArea(disp)

		// Minimum width stays compact when toolbar isn't shown so short lyrics tightly hug the screen edge
		padX := float32(12)
		strokeBuf := float32(10)
		minWinW := float32(128)
		if !locked && lk.hover {
			minWinW = 424
		}
		maxWinW := computeLyricsMaxWidth(area, anchor, d.anchorRightGap, d.anchorLeftGap, minWinW)

		// 1. Measure natural single-line width of both lines
		baseSize2 := max(15, fontSize*0.72)
		w1, h1Natural := measureTextSize(line1Text, fontFamily, fontSize, 800, 0)
		w2, h2Natural := float32(0), float32(0)
		if line2Text != "" {
			w2, h2Natural = measureTextSize(line2Text, fontFamily, baseSize2, 600, 0)
		}

		// 2. Tight adaptive width bounded by anchor-aware maxWinW
		contentW := max(w1, w2)
		neededW := max(minWinW, contentW+padX*2+strokeBuf)
		targetW := min(neededW, maxWinW)
		usableW := max(80, targetW-padX*2)

		// 3. Adaptive font downscale or wrapping when text exceeds usableW
		line1FontSize := fontSize
		line2FontSize := baseSize2
		wrapLimit1 := max(80, usableW-4)
		wrapLimit2 := max(80, usableW-4)

		line1WrappedH := h1Natural
		if w1 > wrapLimit1 && w1 > 0 {
			if w1 <= wrapLimit1*1.22 {
				scale := wrapLimit1 / w1
				line1FontSize = max(18.0, fontSize*scale)
			} else {
				line1FontSize = max(20.0, fontSize*0.88)
				_, line1WrappedH = measureTextSize(line1Text, fontFamily, line1FontSize, 800, usableW)
			}
		}

		line2WrappedH := h2Natural
		if w2 > wrapLimit2 && w2 > 0 {
			if w2 <= wrapLimit2*1.22 {
				scale := wrapLimit2 / w2
				line2FontSize = max(13.0, baseSize2*scale)
			} else {
				line2FontSize = max(14.0, baseSize2*0.9)
				_, line2WrappedH = measureTextSize(line2Text, fontFamily, line2FontSize, 600, usableW)
			}
		}

		// 4. Dynamic target height
		totalNeededH := 28 + line1WrappedH + 14
		if line2Text != "" {
			totalNeededH += line2WrappedH + 6
		}
		targetH := max(116.0, totalNeededH+8)
		if targetH > float32(area.Height-16) {
			targetH = float32(area.Height - 16)
		}

		// 5. Anchor-preserving window position
		newX, newY := computeLyricsOrigin(area, anchor, d.anchorRightGap, d.anchorLeftGap, d.centerX, d.screenY, targetW, targetH)

		// 6. Update bounds when size or position shifts
		sizeShift := math.Abs(float64(float32(b.Width)-targetW)) >= 2 || math.Abs(float64(float32(b.Height)-targetH)) >= 2
		posShift := math.Abs(float64(b.X-newX)) >= 2 || math.Abs(float64(b.Y-newY)) >= 2
		if sizeShift || posShift {
			d.targetW = targetW
			d.targetH = targetH
			d.w = targetW
			d.h = targetH

			newBounds := mygo.Rectangle{
				X:      newX,
				Y:      newY,
				Width:  int(math.Round(float64(targetW))),
				Height: int(math.Round(float64(targetH))),
			}
			if newBounds != b {
				d.updatingBounds = true
				d.expectedBounds = newBounds
				d.ignoreMoveUntil = time.Now().Add(400 * time.Millisecond)
				d.win.SetBounds(newBounds)
				b = d.win.Bounds()
				d.expectedBounds = b
				d.updatingBounds = false
			}
		}

		var align style.Alignment
		switch anchor {
		case anchorRight:
			align = style.End
		case anchorLeft:
			align = style.Start
		default:
			align = style.Center
		}

		wrap := ui.Box().Key("desktop-wrap").Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Padding(4, padX), style.Background(style.Transparent),
		).OnHover(func(in bool) {
			if !locked && in && !d.toolbarHover {
				d.toolbarHover = true
				d.toolbarHoverSig.Set(true)
			}
		})
		if !locked {
			wrap.DragWindow()
		}

		wrap.Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.SpaceBetween)).Children(func() {
				// Top row: hover toolbar when unlocked, or unlock button when locked and mouse is over lyrics
				if !locked {
					if lk.hover {
						d.toolbar(activeColor, align)
					} else {
						ui.Box().Style(style.Height(28))
					}
				} else if lk.inside {
					btnHovered := ui.NewSignal(false)
					ui.Row().Key("unlock-wrap").Style(style.Height(28), style.Justify(align)).Children(func() {
						btn := ui.ButtonBase().Key("unlock-btn").Style(
							style.Height(28), style.PaddingX(14), style.Gap(6), style.Radius(14),
							style.BorderWidth(0.8),
							style.Shadow(style.BoxShadow{Y: 4, Blur: 12, Spread: -2, Color: style.RGBA(0, 0, 0, 0.45)}),
							style.Align(style.Center),
							style.Dynamic(func() style.Attr {
								if d.overUnlockSig.Get() || btnHovered.Get() {
									return style.Of(
										style.Background(style.RGBA(40, 40, 50, 0.98)),
										style.BorderColor(activeColor),
									)
								}
								return style.Of(
									style.Background(style.RGBA(25, 25, 30, 0.94)),
									style.BorderColor(style.RGBA(255, 255, 255, 0.3)),
								)
							}),
						).FocusRing(false).Label(T("Unlock Desktop Lyrics")).OnHover(func(in bool) {
							btnHovered.Set(in)
						}).OnClick(func() {
							a.setDesktopLyricsLocked(false)
						})
						btn.Children(func() {
							ui.Icon(iconUnlock).Style(style.Width(14), style.Height(14), style.TextColor(activeColor))
							ui.Text(T("Unlock Lyrics")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Hex("#ffffff")))
						})
					})
				} else {
					ui.Box().Style(style.Height(28))
				}

				// Lyrics container aligned to anchor so short/long lyrics stay anchored cleanly
				ui.Column().Key("lyrics-container").Style(style.Grow(1), style.Justify(style.Center), style.Align(align), style.Gap(6)).Children(func() {
					var words []lyrics.Word
					if cur >= 0 && cur < len(lines) {
						words = currentWords
					}
					var richLine1 func()
					if len(words) > 0 {
						lineStart := lines[cur].At
						_ = lineStart
						richLine1 = func() {
							for wi, wd := range words {
								w := wd
								ui.Text(w.Text).Key(wi).Style(style.TextColor(func() style.Color {
									pos := d.posSig.Get()
									lit := clamp01(float32((pos - w.Start).Seconds() / max(0.05, (w.End-w.Start).Seconds())))
									return activeColor.Alpha(0.45 + 0.55*lit)
								}))
							}
						}
					}
					shadowedLyricsLine(
						"line1", line1Text, richLine1, fontFamily,
						line1FontSize, 800, 1.2, -0.2, usableW, align,
						activeColor, style.RGBA(0, 0, 0, 0.85),
					)
					if line2Text != "" {
						shadowedLyricsLine(
							"line2", line2Text, nil, fontFamily,
							line2FontSize, 600, 1.2, -0.1, usableW, align,
							secondaryColor, style.RGBA(0, 0, 0, 0.78),
						)
					}
				})

				// Bottom padding spacer
				ui.Box().Style(style.Height(4))
			})
		})
	})
}

var lyricsOutlineOffsets = [4][2]float32{
	{-1.3, -1.3},
	{1.3, -1.3},
	{-1.3, 1.3},
	{1.3, 1.3},
}

func shadowedLyricsLine(
	key, text string,
	rich func(),
	fontFamily string,
	size float32, weight int, lineHeight, letterSpacing, width float32,
	align style.Alignment,
	fgColor, outlineColor style.Color,
) {
	base := []style.Attr{
		style.Width(width),
		style.TextAlign(align),
		style.FontSize(size),
		style.FontWeight(style.Weight(weight)),
		style.LineHeight(lineHeight),
		style.LetterSpacing(letterSpacing),
	}
	if fontFamily != "" {
		base = append(base, style.Font(fontFamily))
	}
	ui.Box().Key(key).Style(style.Position(style.Relative), style.Width(width)).Children(func() {
		ui.Text(text).Style(append(slices.Clone(base),
			style.Position(style.Absolute),
			style.Top(float32(2)),
			style.Left(float32(0)),
			style.TextColor(style.RGBA(0, 0, 0, 0.9)),
			style.Blur(float32(3)),
		)...).PassThrough(true)
		for _, off := range lyricsOutlineOffsets {
			ui.Text(text).Style(append(slices.Clone(base),
				style.Position(style.Absolute),
				style.Top(off[1]),
				style.Left(off[0]),
				style.TextColor(outlineColor),
			)...).PassThrough(true)
		}
		if rich != nil {
			ui.RichText(rich).Style(base...)
		} else {
			ui.Text(text).Style(append(slices.Clone(base), style.TextColor(fgColor))...)
		}
	})
}

func measureTextSize(text, font string, size float32, weight int, wrapWidth float32) (float32, float32) {
	if text == "" || size <= 0 {
		return 0, 0
	}
	attrs := []style.Attr{style.FontSize(size), style.FontWeight(style.Weight(weight))}
	if font != "" {
		attrs = append(attrs, style.Font(font))
	}
	lay := ui.ShapeText(text, style.Of(attrs...), wrapWidth)
	w, h := lay.Width, lay.Height
	if w <= 0 {
		w = estimateTextWidth(text, size)
	}
	if h <= 0 {
		h = size * 1.25
	}
	return w, h
}

func estimateTextWidth(text string, fontSize float32) float32 {
	if text == "" || fontSize <= 0 {
		return 0
	}
	var total float32
	for _, r := range text {
		switch {
		case r > 0x2e80:
			total += fontSize * 1.05
		case r == ' ' || r == '\t':
			total += fontSize * 0.35
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			if r == 'i' || r == 'l' || r == 'j' || r == 'f' || r == 't' || r == 'r' {
				total += fontSize * 0.35
			} else if r == 'm' || r == 'w' {
				total += fontSize * 0.8
			} else {
				total += fontSize * 0.55
			}
		case r >= 'A' && r <= 'Z':
			if r == 'I' || r == 'J' {
				total += fontSize * 0.4
			} else if r == 'M' || r == 'W' {
				total += fontSize * 0.9
			} else {
				total += fontSize * 0.7
			}
		case r == '.' || r == ',' || r == '!' || r == '?' || r == ':' || r == ';' || r == '\'' || r == '"':
			total += fontSize * 0.35
		case r == '-' || r == '_' || r == '/' || r == '(' || r == ')' || r == '[' || r == ']':
			total += fontSize * 0.45
		default:
			if r > 0x7f {
				total += fontSize * 0.9
			} else {
				total += fontSize * 0.55
			}
		}
	}
	return total + fontSize*0.2
}

func (d *desktopLyrics) toolbar(activeColor style.Color, justify style.Alignment) {
	a := d.a
	pl := a.pl

	ui.Row().Key("tb-wrap").Style(style.Justify(justify)).Children(func() {
		ui.Row().Key("tb").Style(
			style.Height(28), style.PaddingX(10), style.Gap(6), style.Radius(14),
			style.Background(style.RGBA(25, 25, 30, 0.92)),
			style.BorderWidth(0.5), style.BorderColor(style.RGBA(255, 255, 255, 0.2)),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 12, Spread: -2, Color: style.RGBA(0, 0, 0, 0.35)}),
			style.Align(style.Center),
		).Children(func() {

			// Drag handle
			ui.Row().Key("drag-handle").Style(style.Align(style.Center), style.Gap(3), style.PaddingX(4)).DragWindow().Children(func() {
				ui.Icon(iconMove).Style(style.Width(13), style.Height(13), style.TextColor(style.RGBA(255, 255, 255, 0.6)))
			})

			// Prev
			toolIconBtn(iconPrev, 13, style.RGBA(255, 255, 255, 0.85), T("Previous")).Key("prev").OnClick(func() {
				pl.Prev()
			})

			// Play / Pause
			playIcon := func() *ui.SVG {
				if a.ps.playing.Get() {
					return iconPause
				}
				return iconPlay
			}
			toolButtonBase(T("Play/Pause")).Key("play").OnClick(func() {
				pl.TogglePlay()
			}).Children(func() {
				ui.Icon(playIcon).Style(style.Width(13), style.Height(13), style.TextColor(style.RGBA(255, 255, 255, 0.95)))
			})

			// Next
			toolIconBtn(iconNext, 13, style.RGBA(255, 255, 255, 0.85), T("Next")).Key("next").OnClick(func() {
				pl.Next()
			})

			// Divider
			ui.Box().Style(style.Width(1), style.Height(14), style.Background(style.RGBA(255, 255, 255, 0.2)))

			// Color theme cycle
			toolButtonBase(T("Lyrics Color")).Key("color-btn").OnClick(func() {
				a.cycleDesktopLyricsColor()
			}).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					ui.Box().Style(
						style.Width(11), style.Height(11), style.Radius(6),
						style.Background(activeColor), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, 0.4)),
					)
					ui.Icon(iconPalette).Style(style.Width(13), style.Height(13), style.TextColor(style.RGBA(255, 255, 255, 0.85)))
				})
			})

			// Font size cycle
			toolButtonBase(T("Desktop Lyrics Font Size")).Key("font-size-btn").OnClick(func() {
				a.cycleDesktopLyricsFontSize()
			}).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
					ui.Icon(iconFontSize).Style(style.Width(12), style.Height(12), style.TextColor(style.RGBA(255, 255, 255, 0.85)))
					ui.Text(fmt.Sprintf("%d", int(a.desktopLyricsFontSize()))).Style(style.FontSize(11), style.FontWeight(700), style.TextColor(style.RGBA(255, 255, 255, 0.85)))
				})
			})

			// Font family cycle
			toolButtonBase(T("Lyrics Font")).Key("font-family-btn").OnClick(func() {
				a.cycleDesktopLyricsFont()
			}).Children(func() {
				ui.Text("Aa").Style(style.FontSize(11), style.FontWeight(700), style.TextColor(style.RGBA(255, 255, 255, 0.85)))
			})

			// Anchor alignment cycle (Center / Anchor Right / Anchor Left)
			alignIcon := iconAlignCenter
			alignLabel := T("Anchor Center")
			switch d.effectiveAnchor() {
			case anchorRight:
				alignIcon = iconAlignRight
				alignLabel = T("Anchor Right")
			case anchorLeft:
				alignIcon = iconAlignLeft
				alignLabel = T("Anchor Left")
			}
			toolIconBtn(alignIcon, 13, style.RGBA(255, 255, 255, 0.85), alignLabel).Key("align-btn").OnClick(func() {
				a.cycleDesktopLyricsAnchor()
			})

			// Choose Lyrics picker
			if tr := pl.Current(); tr != nil && tr.ShowID == "" {
				toolIconBtn(iconLyrics, 13, style.RGBA(255, 255, 255, 0.85), T("Choose Lyrics…")).Key("choose-lyrics").OnClick(func() {
					a.openLyricsPicker(tr)
				})
			}

			// Divider
			ui.Box().Style(style.Width(1), style.Height(14), style.Background(style.RGBA(255, 255, 255, 0.2)))

			// Lock button
			toolIconBtn(iconLock, 13, style.RGBA(255, 255, 255, 0.85), T("Lock Lyrics (click-through)")).Key("lock").OnClick(func() {
				a.setDesktopLyricsLocked(true)
			})

			// Close button
			toolIconBtn(iconX, 13, style.RGBA(255, 255, 255, 0.7), T("Close Desktop Lyrics")).Key("close").OnClick(func() {
				a.setDesktopLyrics(false)
			})
		})
	})
}

func toolButtonBase(label string) ui.Element {
	hovered := ui.NewSignal(false)
	return ui.ButtonBase().Style(
		style.Height(22), style.PaddingX(5), style.Radius(4),
		style.Align(style.Center),
		style.Background(func() style.Color {
			if hovered.Get() {
				return style.RGBA(255, 255, 255, 0.15)
			}
			return style.Transparent
		}),
	).FocusRing(false).Label(label).Tooltip(label).OnHover(func(in bool) {
		hovered.Set(in)
	})
}

func toolIconBtn(icon *ui.SVG, size float32, col style.Color, label string) ui.Element {
	b := toolButtonBase(label)
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(size), style.Height(size), style.TextColor(col))
	})
	return b
}

func (a *app) setDesktopLyrics(on bool) {
	a.settings.DesktopLyrics = on
	a.changed()
	if a.desktopLyrics != nil {
		if on {
			a.desktopLyrics.show()
		} else {
			a.desktopLyrics.hide()
		}
	}
	a.redraw()
}

func (a *app) toggleDesktopLyrics() {
	a.setDesktopLyrics(!a.settings.DesktopLyrics)
}

func (a *app) setDesktopLyricsLocked(locked bool) {
	a.settings.DesktopLyricsLocked = locked
	a.changed()
	if a.desktopLyrics != nil {
		a.desktopLyrics.applyLock(locked)
	}
	a.redraw()
}

func (a *app) toggleDesktopLyricsLock() {
	a.setDesktopLyricsLocked(!a.settings.DesktopLyricsLocked)
}

func (a *app) setDesktopLyricsAnchor(anchor string) {
	switch anchor {
	case anchorRight, anchorLeft, anchorCenter:
	default:
		anchor = anchorCenter
	}

	a.settings.DesktopLyricsAnchor = anchor
	if d := a.desktopLyrics; d != nil {
		d.anchorMode = anchor
		area := displayWorkArea(mygo.Screen.PrimaryDisplay())
		if d.win != nil {
			area = displayWorkArea(mygo.Screen.DisplayMatching(d.win.Bounds()))
		}
		switch anchor {
		case anchorRight:
			d.anchorRightGap = 8
			a.settings.DesktopLyricsRightGap = 8
		case anchorLeft:
			d.anchorLeftGap = 8
			a.settings.DesktopLyricsLeftGap = 8
		default:
			d.centerX = float32(area.X) + float32(area.Width)/2
			a.settings.DesktopLyricsCenterX = d.centerX
		}
		d.redraw()
	}
	a.changed()
	a.redraw()
}

func (a *app) cycleDesktopLyricsAnchor() {
	cur := anchorCenter
	if a.desktopLyrics != nil {
		cur = a.desktopLyrics.effectiveAnchor()
	} else if a.settings.DesktopLyricsAnchor != "" {
		cur = a.settings.DesktopLyricsAnchor
	}
	switch cur {
	case anchorCenter:
		a.setDesktopLyricsAnchor(anchorRight)
	case anchorRight:
		a.setDesktopLyricsAnchor(anchorLeft)
	default:
		a.setDesktopLyricsAnchor(anchorCenter)
	}
}

func (a *app) cycleDesktopLyricsColor() {
	themes := lyricsThemes
	at := 0
	for i, t := range themes {
		if t.id == a.settings.DesktopLyricsColor {
			at = i
			break
		}
	}
	next := (at + 1) % len(themes)
	a.settings.DesktopLyricsColor = themes[next].id
	a.changed()
	if a.desktopLyrics != nil {
		a.desktopLyrics.redraw()
	}
	a.redraw()
}

func (a *app) cycleDesktopLyricsFont() {
	fonts := lyricsFonts
	at := 0
	for i, f := range fonts {
		if f.id == a.settings.DesktopLyricsFont {
			at = i
			break
		}
	}
	next := (at + 1) % len(fonts)
	a.settings.DesktopLyricsFont = fonts[next].id
	a.changed()
	if a.desktopLyrics != nil {
		a.desktopLyrics.redraw()
	}
	a.redraw()
}

func (a *app) cycleDesktopLyricsFontSize() {
	sizes := []float32{24, 28, 32, 38, 44}
	current := a.desktopLyricsFontSize()
	at := 2
	for i, sz := range sizes {
		if sz == current {
			at = i
			break
		}
	}
	next := (at + 1) % len(sizes)
	a.settings.DesktopLyricsFontSize = sizes[next]
	a.changed()
	if a.desktopLyrics != nil {
		a.desktopLyrics.redraw()
	}
	a.redraw()
}

func (a *app) desktopLyricsFontSize() float32 {
	if a.settings.DesktopLyricsFontSize > 0 {
		return a.settings.DesktopLyricsFontSize
	}
	return 32
}

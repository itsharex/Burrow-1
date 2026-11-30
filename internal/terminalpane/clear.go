package terminalpane

import (
	"bytes"
	"fmt"
	"math"
	"unsafe"
)

// eraseObserver identifies complete ED instructions in the VT byte stream.
// Ghostty still consumes every byte and owns the cursor, screens and history.
type eraseObserver struct {
	state escapeState
	mode  byte
}

type escapeState uint8

const (
	ground escapeState = iota
	escape
	csiStart
	csiParameter
	csiTrailing
)

// ESC starts a new escape sequence even inside a control string. Printable
// payloads, including "[2J" in titles or graphics data, pass through unchanged.
func (o *eraseObserver) write(t *Terminal, data []byte) error {
	g := t.g
	start := 0
	if len(data) == 0 {
		return nil
	}
	if t.clearPending {
		// Inserting a local scroll into a partial SSH escape or UTF-8 character
		// would cancel that sequence. Let Ghostty finish exactly its prefix first.
		var consumed uintptr
		rc := g.untilGround(g.term, &data[0], uintptr(len(data)), &consumed)
		if rc == noValue {
			return nil
		}
		if err := nativeError(rc); err != nil {
			return err
		}
		t.clearPending = false
		o.state = ground
		if !g.alternate() {
			t.clearLocal()
		}
		data = data[consumed:]
	}
	if err := t.trackOutput(); err != nil {
		return err
	}
	for i := 0; i < len(data); i++ {
		if o.state == ground {
			n := bytes.IndexByte(data[i:], 0x1b)
			if n < 0 {
				break
			}
			i += n
		}
		b := data[i]
		switch {
		case b == 0x1b:
			o.state = escape
			continue
		case b == 0x18 || b == 0x1a:
			o.state = ground
			continue
		case b < 0x20 || b == 0x7f:
			continue
		case o.state == escape && b == '[':
			o.state = csiStart
			o.mode = 0
			continue
		case o.state == csiStart && b == '?':
			o.state = csiParameter
			continue
		}
		params := o.state == csiStart || o.state == csiParameter
		switch {
		case params && o.mode == 0 && b >= '0' && b <= '2':
			o.state = csiParameter
			o.mode = b - '0'
		case params && b == ';':
			o.state = csiTrailing
		case (params || o.state == csiTrailing) && b == 'J':
			// Apply the prefix before consulting the actual screen and cursor. The
			// suffix may already contain new output or another screen switch.
			g.write(data[start : i+1])
			start = i + 1
			o.state = ground
			if !g.alternate() && g.erasedWholeScreen(o.mode) {
				if err := t.startPage(); err != nil {
					return err
				}
				if err := t.trackOutput(); err != nil {
					return err
				}
			}
		default:
			o.state = ground
		}
	}
	g.write(data[start:])
	return nil
}
func (g *grid) erasedWholeScreen(mode byte) bool {
	if mode == 2 {
		return true
	}
	x, y := g.cursorPosition()
	if mode == 0 {
		return x == 0 && y == 0
	}
	return int(x) == g.cols-1 && int(y) == g.rows-1
}

func (g *grid) cursorPosition() (x, y uint16) {
	g.getTerm(g.term, 3, unsafe.Pointer(&x))
	g.getTerm(g.term, 4, unsafe.Pointer(&y))
	return
}

// ACTIVE (tag 0) refers to the live screen even while the user reads history.
func (g *grid) trackActiveTop(handle *uintptr) error {
	if *handle == 0 {
		return nativeError(g.trackPoint(g.term, gridPoint{}, handle))
	}
	return nativeError(g.movePoint(*handle, g.term, gridPoint{}))
}

func (t *Terminal) startPage() error {
	t.resetSlide()
	return t.g.trackActiveTop(&t.g.pageStart)
}

type pagePoint struct {
	X uint16
	Y uint32
}

func (g *grid) locate(handle *uintptr) (pagePoint, bool, error) {
	if *handle == 0 || g.alternate() {
		return pagePoint{}, false, nil
	}
	var p pagePoint
	switch rc := g.trackedPoint(*handle, 2, unsafe.Pointer(&p)); rc {
	case 0:
		return p, true, nil
	case noValue: // the marked page was pruned or reset.
		g.freePoint(*handle)
		*handle = 0
		return pagePoint{}, false, nil
	default:
		return p, false, nativeError(rc)
	}
}

func (g *grid) protectPageOnResize(cols, rows int) (bool, error) {
	if cols == g.cols && rows <= g.rows {
		return false, nil
	}
	start, ok, err := g.locate(&g.pageStart)
	if err != nil || !ok {
		return false, err
	}
	// Reflow can merge pre-clear cells into the active screen. Pure growth
	// can pull history normally when every pulled row belongs to this page.
	if cols != g.cols {
		return true, nil
	}
	bar, err := g.scrollbar()
	if err != nil {
		return false, err
	}
	first := int(start.Y)
	if start.X != 0 {
		first++
	}
	earliest := max(0, int(bar.Total-bar.Len)-(rows-g.rows))
	return earliest < first, nil
}

// Follow the active top across a batch of remote writes, including writes
// that arrive between a gesture landing at the bottom and its next paint.
func (t *Terminal) trackOutput() error {
	if !t.follow || t.outputPending || t.layout.Rows == 0 || t.g.alternate() {
		return nil
	}
	if err := t.g.trackActiveTop(&t.g.outputStart); err != nil {
		return err
	}
	t.outputPending = true
	return nil
}
func (t *Terminal) outputDistance(bar scrollRange) float64 {
	if !t.outputPending {
		return 0
	}
	p, ok, err := t.g.locate(&t.g.outputStart)
	t.report(err)
	if !ok {
		return 0
	}
	// Ghostty scrolls by whole rows. The first visible movement uses up the
	// space below the previous grid before any text needs to leave the body.
	return max(0, t.livePosition(bar.Total-bar.Len)-t.livePosition(uint64(p.Y)))
}

type pageClip struct{ top, prefixWidth, prefixBottom float32 }

// Gradually uncover the actual history as the viewport leaves the live tail.
func (t *Terminal) pageClip() pageClip {
	f, l := t.visible, t.layout
	if !f.hasPageStart {
		return pageClip{}
	}
	live := t.livePosition(f.scroll.Total - f.scroll.Len)
	cut := float64(l.GridTop) + (float64(f.pageStart.Y)-live)*float64(l.LineHeight)
	if t.follow {
		cut += t.lag * float64(l.LineHeight)
	} else {
		cut -= (live - t.position(f.scroll)) * float64(l.LineHeight)
	}
	clamp := func(y float64) float32 { return float32(math.Max(0, math.Min(float64(l.Height), y))) }
	mask := pageClip{top: clamp(cut)}
	// Reflow can join a saved soft wrap and the first post-clear cell on
	// the same physical row. The tracked column separates the two.
	if f.pageStart.X > 0 && cut+float64(l.LineHeight) > 0 {
		mask.prefixWidth = min(l.Width, l.Side+float32(f.pageStart.X)*l.CellWidth)
		mask.prefixBottom = clamp(cut + float64(l.LineHeight))
	}
	return mask
}
func (m pageClip) topAt(x float32) float32 {
	if x < m.prefixWidth {
		return m.prefixBottom
	}
	return m.top
}

func (t *Terminal) clearLocal() {
	_, y := t.g.cursorPosition()
	scroll := int(y)
	// Keep the whole editing line when the prompt or input wraps across rows.
	for scroll > 0 {
		ref := gridRef{Size: unsafe.Sizeof(gridRef{})}
		var raw uint64
		var wraps bool
		if t.g.point(t.g.term, gridPoint{Y: uint32(scroll - 1)}, &ref) != 0 || t.g.refRow(&ref, &raw) != 0 || t.g.rowData(raw, 1, unsafe.Pointer(&wraps)) != 0 || !wraps {
			break
		}
		scroll--
	}
	t.bottom()
	t.g.setTerm(t.g.term, 21, nil)
	if scroll > 0 {
		t.g.write(fmt.Appendf(nil, "\x1b[%dS\x1b[%dA", scroll, scroll))
	}
	t.report(t.startPage())
	t.revision++
}

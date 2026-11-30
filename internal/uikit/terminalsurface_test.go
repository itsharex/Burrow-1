package uikit

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zeroy1024/Burrow/internal/theme"
)

func TestTerminalPaneCardCompositesChromeBeforeClipping(t *testing.T) {
	const radius = 10
	colors := TerminalColors{Background: color.NRGBA{R: 30, G: 30, B: 46, A: 255}}
	background := Color(colors.Background)
	render := func(withChrome, translucent bool) *image.RGBA {
		return ui.Render(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ui.RGB(232, 230, 230)).Children(func() {
				ui.Box(c).Absolute().Top(8).Left(8).Size(64, 48).Children(func() {
					if !withChrome {
						ui.Box(c).Fill().Radius(radius).Background(background)
						return
					}
					card := TerminalPaneCard(c, radius, colors, true)
					card.Children(func() {
						ScrollFade(c, EdgeBottom, ScrollFadeProps{
							Height: 24, Background: background, Translucent: translucent,
						})
					})
				})
			})
		}, 80, 64, 2)
	}
	corner := image.Rect(12, 80, 50, 116)
	reference := render(false, false)
	for _, translucent := range []bool{false, true} {
		got := render(true, translucent)
		for y := corner.Min.Y; y < corner.Max.Y; y++ {
			for x := corner.Min.X; x < corner.Max.X; x++ {
				if got.RGBAAt(x, y) != reference.RGBAAt(x, y) {
					t.Fatalf("translucent=%t, corner pixel (%d, %d) = %v, single rounded fill = %v",
						translucent, x, y, got.RGBAAt(x, y), reference.RGBAAt(x, y))
				}
			}
		}
	}
}

func TestTerminalPaneFocusKeepsSplitGapClear(t *testing.T) {
	const scale = 2
	const left, top, width, height, gap = 4, 4, 32, 40, 8
	surface := theme.Dark()
	colors := TerminalColors{Background: color.NRGBA{R: 30, G: 30, B: 46, A: 255}}
	window := color.NRGBA{R: 232, G: 230, B: 230, A: 255}
	ring := color.RGBA(surface.C.PaneFocus.RingFocused[0].Color)
	gapStart, gapEnd := (left+width)*scale, (left+width+gap)*scale
	y := (top + height/2) * scale
	for active := range 2 {
		got := ui.Render(func(c *ui.Context) {
			ui.Box(c).Fill().Background(Color(window)).Children(func() {
				for index := range 2 {
					props := PaneProps{Surface: surface, Multiple: true, Focused: index == active}
					pane := Pane(c, props).Absolute().Top(top).Left(float32(left+index*(width+gap))).Size(width, height)
					pane.Children(func() {
						card := TerminalPaneCard(c, surface.C.Pane.Radius, colors, true)
						StylePaneFocus(pane, card, props)
					})
				}
			})
		}, 80, 48, scale)
		for x := gapStart; x < gapEnd; x++ {
			if pixel := got.RGBAAt(x, y); pixel != color.RGBA(window) {
				t.Fatalf("focused pane %d paints into the divider gap at x=%d: %v", active, x, pixel)
			}
		}
		edge := [2]int{gapStart - 1, gapEnd}[active]
		if pixel := got.RGBAAt(edge, y); pixel != ring {
			t.Errorf("focused pane %d inner edge = %v, want %v", active, pixel, ring)
		}
	}
}

func TestScrollFadeBlursContentPassingUnderBars(t *testing.T) {
	const width, height, bar = 96, 100, 20
	first, last := ui.RGB(255, 0, 0), ui.RGB(0, 255, 0)
	translucent := true
	pane := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Top(0).Height(bar).Background(first)
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(bar).Background(last)
			props := ScrollFadeProps{Height: bar, Translucent: translucent, Background: ui.RGB(0, 0, 0)}
			ScrollFade(c.Key("top"), EdgeTop, props)
			ScrollFade(c.Key("bottom"), EdgeBottom, props)
		})
	}, width, height)
	check := func() {
		t.Helper()
		frame := pane.Image()
		for _, edge := range []struct {
			barY, bodyY int
			want        ui.Color
		}{{bar - 3, bar + 10, first}, {height - bar + 3, height - bar - 10, last}} {
			tint := frame.RGBAAt(width/2, edge.barY)
			if edge.want.R > 0 && int(tint.R)-int(tint.G) < 20 || edge.want.G > 0 && int(tint.G)-int(tint.R) < 20 {
				t.Fatalf("bar at y=%d has tint %v, expected the underlying color %v", edge.barY, tint, edge.want)
			}
			body := frame.RGBAAt(width/2, edge.bodyY)
			if body.R != 0 || body.G != 0 {
				t.Fatalf("body at y=%d changed to %v, want black", edge.bodyY, body)
			}
		}
	}
	check()
	first, last = last, first
	pane.Frame()
	check()
	translucent = false
	pane.Frame()
	for _, y := range []int{bar - 3, height - bar + 3} {
		if pixel := pane.Image().RGBAAt(width/2, y); pixel.R != 0 || pixel.G != 0 {
			t.Fatalf("opaque bar sampled the content at y=%d: %v", y, pixel)
		}
	}
}

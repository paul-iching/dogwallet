// Package components adapts the wallet's immediate-mode controls to Lobe MyGo.
package components

import (
	"image/color"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"rsc.io/qr"
)

type ThemeConfig struct {
	Background, Surface, SurfaceAlt, Border, Primary, PrimaryFg, TextMain, TextMuted, Success, Warning, Danger color.RGBA
}

func rgba(c color.RGBA) ui.Color { return ui.RGBA(c.R, c.G, c.B, float32(c.A)/255) }

// The wallet has one window and a fixed set of palettes. NewConfig keeps a
// permanent registration, so create it only once per palette on the UI thread.
var configs = make(map[ThemeConfig]*theme.Config)

func ApplyTheme(c *ui.Context, p ThemeConfig) {
	cfg := configs[p]
	if cfg == nil {
		t := *theme.Dark()
		if p.Background.R > 128 {
			t = *theme.Light()
		}
		t.BgLayout, t.BgContainer, t.BgContainerSecondary = rgba(p.Background), rgba(p.Surface), rgba(p.SurfaceAlt)
		t.Primary, t.Border, t.Text, t.TextSecondary = rgba(p.Primary), rgba(p.Border), rgba(p.TextMain), rgba(p.TextMuted)
		t.Success, t.Warning, t.Error = rgba(p.Success), rgba(p.Warning), rgba(p.Danger)
		t.PrimaryForeground = rgba(p.PrimaryFg)
		t.FillTertiary = t.BgContainerSecondary
		t.PrimaryHover, t.PrimaryActive = t.Primary, t.Primary
		if p.Background.R <= 128 {
			t.BorderSecondary = ui.RGBA(121, 131, 153, 1)
			t.PrimaryForeground = ui.RGBA(8, 14, 25, 1)
			t.TextSecondary = ui.RGBA(181, 190, 205, 1)
		} else {
			t.BorderSecondary = ui.RGBA(100, 116, 139, 1)
			t.TextSecondary = ui.RGBA(71, 85, 105, 1)
			t.Success = ui.RGBA(6, 115, 78, 1)
			t.Warning = ui.RGBA(146, 64, 14, 1)
		}
		t.Border = t.TextSecondary.Alpha(.38)
		cfg = theme.NewConfig(t, t)
		configs[p] = cfg
	}
	cfg.Apply(c)
}
func Container(c *ui.Context, body func()) { ui.Column(c).FillWidth().Gap(12).Children(body) }
func Row(c *ui.Context, body func()) {
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(body)
}
func Card(c *ui.Context, body func()) {
	ui.Column(c).FillWidth().Padding(15).Gap(12).Radius(18).Background(theme.TokensOf(c).BgContainer).Border(1, theme.TokensOf(c).TextSecondary.Alpha(.11)).Children(body)
}
func Button(c *ui.Context, label string, click func()) {
	if action.Button(c, label, action.ButtonProps{Variant: action.Filled}).Height(40).Radius(10).Clicked() {
		click()
		c.Invalidate()
	}
}
func Input(c *ui.Context, label string, value *string) {
	Label(c, label)
	field.Input(c, value, field.InputProps{Size: theme.Large, Placeholder: ""})
}
func PasswordInput(c *ui.Context, label string, value *string) bool {
	Label(c, label)
	return field.Input(c, value, field.InputProps{Size: theme.Large, Placeholder: ""}).Password().Changed()
}
func Text(c *ui.Context, s string) { ui.Text(c, s).TextColor(theme.TokensOf(c).Text) }
func Title(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(22).FontWeight(700).TextColor(theme.TokensOf(c).Text)
}
func CodeBlock(c *ui.Context, s string) {
	ui.Column(c).FillWidth().Padding(10).Radius(10).Background(theme.TokensOf(c).BgContainerSecondary).Children(func() { ui.Text(c, s).Selectable().FontSize(14).TextColor(theme.TokensOf(c).Text) })
}
func Alert(c *ui.Context, s string) { feedback.Alert(c, s, feedback.AlertProps{}) }
func Modal(c *ui.Context, body func(), dismiss func()) {
	open := true
	feedback.Modal(c, &open, feedback.ModalProps{NoFooter: true}, body)
	if !open {
		dismiss()
	}
}
func QRCode(c *ui.Context, s string, size int) {
	q, err := qr.Encode(s, qr.M)
	if err != nil || s == "" {
		Alert(c, "无法生成收款二维码")
		return
	}
	ui.Row(c).FillWidth().Center().Children(func() {
		ui.Box(c).Background(ui.RGBA(255, 255, 255, 1)).Padding(8).Radius(12).Children(func() {
			ui.Box(c).Size(float32(size), float32(size)).Draw(func(p *ui.Painter, r ui.Rect) {
				step := size / (q.Size + 8)
				inset := float32((size - step*q.Size) / 2)
				for y := 0; y < q.Size; y++ {
					for x := 0; x < q.Size; x++ {
						if q.Black(x, y) {
							p.Fill(ui.Rect{X: r.X + inset + float32(x*step), Y: r.Y + inset + float32(y*step), W: float32(step), H: float32(step)}, ui.RGBA(0, 0, 0, 1), 0)
						}
					}
				}
			})
		})
	})
}
func Sparkline(c *ui.Context, label string, values []float64) {
	Text(c, label)
	if len(values) < 2 {
		return
	}
	low, high := values[0], values[0]
	for _, v := range values {
		low = min(low, v)
		high = max(high, v)
	}
	ink := theme.TokensOf(c).Primary
	ui.Box(c).FillWidth().Height(64).Draw(func(p *ui.Painter, r ui.Rect) {
		// MyGo's Line draws horizontal or vertical strokes only. Rasterize
		// columns, preserving extrema when many samples fall in a pixel.
		width := int(r.W)
		if width < 2 {
			return
		}
		y := func(v float64) float32 {
			if high == low {
				return r.Y + r.H/2
			}
			return r.Y + 2 + (r.H-4)*float32((high-v)/(high-low))
		}
		last := y(values[0])
		pos := 0
		for x := 0; x < width; x++ {
			f := float64(x) * float64(len(values)-1) / float64(width-1)
			index := int(f)
			v := values[index] + (values[min(index+1, len(values)-1)]-values[index])*(f-float64(index))
			next := y(v)
			top, bottom := min(last, next), max(last, next)
			for ; pos <= index; pos++ {
				v := y(values[pos])
				top = min(v, top)
				bottom = max(v, bottom)
			}
			px := r.X + float32(x)
			p.Fill(ui.Rect{X: px, Y: bottom, W: 1, H: r.Y + r.H - bottom}, ink.Alpha(.09), 0)
			p.Fill(ui.Rect{X: px, Y: top - 1, W: 1, H: bottom - top + 2}, ink, 0)
			last = next
		}
	})
}

func Caption(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(13).TextColor(theme.TokensOf(c).TextSecondary)
}
func Heading(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(17).FontWeight(600).TextColor(theme.TokensOf(c).Text)
}
func Balance(c *ui.Context, s string) {
	ui.Text(c, s).FontSize(32).FontWeight(700).TextColor(theme.TokensOf(c).Text)
}
func Line(c *ui.Context, body func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(body)
}
func Space(c *ui.Context)                               { ui.Box(c).Grow(1) }
func Primary(c *ui.Context, label string, click func()) { control(c, label, true, true, click) }
func Option(c *ui.Context, label string, selected bool, click func()) {
	control(c, label, selected, false, click)
}
func control(c *ui.Context, label string, primary, full bool, click func()) {
	variant := action.Filled
	if primary {
		variant = action.Primary
	}
	b := action.Button(c, label, action.ButtonProps{Variant: variant, Size: theme.Large}).Height(44).Radius(11).FontWeight(600).PaddingX(10)
	if full {
		b.FillWidth()
	} else {
		b.Basis(0).Grow(1).MinWidth(0)
	}
	if primary && (b.Hovered() || b.Pressed()) {
		b.Border(2, theme.TokensOf(c).Text)
	}
	if b.Clicked() {
		click()
		c.Invalidate()
	}
}
func Networks(c *ui.Context, active string, choose func(string)) {
	Line(c, func() {
		for _, key := range []string{"ETH", "BTC", "SOL"} {
			Segment(c, key, key == active, func() { choose(key) })
		}
	})
}
func Header(c *ui.Context, name string, back func()) {
	Line(c, func() { Button(c, "←", back); Title(c, name) })
}
func Badge(c *ui.Context, label string) {
	t := theme.TokensOf(c)
	ui.Box(c).Size(42, 42).Radius(14).Center().Background(t.BgContainerSecondary).Children(func() { ui.Text(c, label).FontWeight(700).FontSize(13).TextColor(t.Primary) })
}
func Brand(c *ui.Context) {
	t := theme.TokensOf(c)
	ui.Column(c).FillWidth().Center().Gap(16).PaddingY(32).Children(func() {
		ui.Box(c).Size(72, 72).Radius(22).Background(t.Primary).Center().Children(func() { ui.Icon(c, lucide.Dog()).Size(46, 46).TextColor(t.PrimaryForeground) })
		ui.Text(c, "DogWallet").FontSize(30).FontWeight(700).TextColor(t.Text)
		Caption(c, "ETH    /    BTC    /    SOL")
	})
}

func IconButton(c *ui.Context, label string, icon *ui.SVG, click func()) {
	if action.ActionIcon(c, icon, action.ActionIconProps{Title: label, BlockSize: 44, GlyphSize: 19}).Clicked() {
		click()
		c.Invalidate()
	}
}
func Tool(c *ui.Context, label string, icon *ui.SVG, active bool, click func()) {
	t := theme.TokensOf(c)
	b := ui.ButtonBase(c).Basis(0).Grow(1).Height(58).Radius(14).Cursor(ui.CursorPointer).Center()
	ink, caption := t.TextSecondary, t.TextSecondary
	if active {
		ink, caption = t.Primary, t.Primary
	}
	if active {
		b.Background(t.Primary.Alpha(.10))
	} else if b.Hovered() || b.Pressed() {
		b.Background(t.BgContainerSecondary)
	}
	b.Children(func() {
		ui.Column(c).Center().Gap(6).Children(func() {
			ui.Icon(c, icon).Size(21, 21).TextColor(ink)
			ui.Text(c, label).FontSize(12).TextColor(caption).SingleLine()
		})
	})
	if b.Clicked() {
		click()
		c.Invalidate()
	}
}
func Swatch(c *ui.Context, color color.RGBA) {
	ui.Box(c).Size(22, 22).Radius(11).Background(rgba(color)).Border(1, theme.TokensOf(c).Border)
}

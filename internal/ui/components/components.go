package components

import (
	"image/color"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/code"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/nav"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

type Context = ui.Context

type ThemeConfig struct {
	Background, Surface, SurfaceAlt, Border color.RGBA
	Primary, PrimaryFg, TextMain, TextMuted color.RGBA
	Success, Warning, Danger                color.RGBA
}

func ApplyTheme(c *ui.Context, _ ThemeConfig) {
	theme.Apply(c)
}

func Container(c *ui.Context, fn func()) {
	tk := theme.TokensOf(c)
	ui.Column(c).Fill().Padding(16).Gap(12).Background(tk.BgLayout).Children(fn)
}

func Row(c *ui.Context, fn func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(fn)
}

func Card(c *ui.Context, fn func()) {
	tk := theme.TokensOf(c)
	ui.Column(c).Padding(12).Gap(8).Radius(10).Background(tk.BgContainer).Border(1, tk.BorderSecondary).Children(fn)
}

func Title(c *ui.Context, s string) {
	display.Text(c, s, display.TextProps{FontSize: 22, Strong: true})
}

func Text(c *ui.Context, s string) {
	display.Text(c, s, display.TextProps{FontSize: 14})
}

func Button(c *ui.Context, label string, onClick func()) {
	if action.Button(c, label, action.ButtonProps{Variant: action.Primary, Size: theme.Large}).Clicked() && onClick != nil {
		onClick()
	}
}

func SecondaryButton(c *ui.Context, label string, onClick func()) {
	if action.Button(c, label, action.ButtonProps{Size: theme.Large}).Clicked() && onClick != nil {
		onClick()
	}
}

func Input(c *ui.Context, placeholder string, value *string) {
	field.Input(c, value, field.InputProps{Placeholder: placeholder, Size: theme.Large})
}

func PasswordInput(c *ui.Context, placeholder string, value *string) {
	el := field.Input(c, value, field.InputProps{Placeholder: placeholder, Size: theme.Large})
	el.Password()
}

func CodeBlock(c *ui.Context, src string) {
	code.Snippet(c, src, code.SnippetProps{})
}

func QRCode(c *ui.Context, value string, size float32) {
	if strings.TrimSpace(value) == "" {
		Alert(c, "无法生成收款二维码")
		return
	}
	code.QRCode(c, value, code.QRCodeProps{
		Size:       size,
		Color:      ui.RGBA(0, 0, 0, 1),
		Background: ui.RGBA(255, 255, 255, 1),
	})
}

func Sparkline(c *ui.Context, title string, vals []float64) {
	tk := theme.TokensOf(c)
	ui.Column(c).Gap(6).Children(func() {
		display.Text(c, title, display.TextProps{FontSize: 13})
		box := ui.Box(c).Height(64).AlignSelf(ui.Stretch)
		if len(vals) < 2 {
			return
		}
		minV, maxV := vals[0], vals[0]
		for _, v := range vals {
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		span := maxV - minV
		if span == 0 {
			span = 1
		}
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			path := new(ui.Path)
			for i, v := range vals {
				x := r.X + r.W*float32(i)/float32(len(vals)-1)
				y := r.Y + r.H - r.H*float32((v-minV)/span)
				if i == 0 {
					path.MoveTo(x, y)
				} else {
					path.LineTo(x, y)
				}
			}
			pt.StrokePath(path, 2, tk.Primary)
		})
	})
}

func Alert(c *ui.Context, msg string) {
	feedback.Alert(c, msg, feedback.AlertProps{Type: feedback.Warning})
}

func Modal(c *ui.Context, fn func()) {
	open := true
	feedback.Modal(c, &open, feedback.ModalProps{Title: "", Width: 420, NoFooter: true}, fn)
}

func BottomNav(c *ui.Context, current string, onSelect func(string)) {
	items := []struct{ id, label string }{
		{"dashboard", "资产"},
		{"history", "交易记录"},
		{"contacts", "地址簿"},
		{"security", "安全中心"},
		{"settings", "偏好设置"},
	}
	ui.Row(c).Gap(4).Justify(ui.SpaceBetween).AlignSelf(ui.Stretch).Children(func() {
		for _, item := range items {
			it := item
			variant := action.Text
			if current == it.id {
				variant = action.Primary
			}
			if action.Button(c, it.label, action.ButtonProps{Variant: variant, Size: theme.Large}).Clicked() && onSelect != nil {
				onSelect(it.id)
			}
		}
	})
}

func Tabs(c *ui.Context, selected *int, labels []string, onChange func(int)) {
	items := make([]nav.TabItem, len(labels))
	for i, label := range labels {
		items[i] = nav.TabItem{Label: label}
	}
	nav.Tabs(c, selected, nav.TabsProps{Items: items}, func(i int) {
		if onChange != nil {
			onChange(i)
		}
	})
}

func SetClipboard(text string) {
	_ = mygo.Clipboard.Write(transfer.TextData(text))
}

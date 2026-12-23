package components

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

func Label(ctx *ui.Context, text string) {
	ui.Text(ctx, text).FontSize(13).FontWeight(600).TextColor(theme.TokensOf(ctx).Text)
}

func Note(ctx *ui.Context, text string) {
	t := theme.TokensOf(ctx)
	ui.Row(ctx).FillWidth().Gap(8).Padding(11).Radius(12).Background(t.Primary.Alpha(.075)).Children(func() {
		ui.Icon(ctx, lucide.Info()).Size(16, 16).TextColor(t.Primary)
		ui.Column(ctx).Basis(0).Grow(1).Children(func() { Caption(ctx, text) })
	})
}

func Search(ctx *ui.Context, hint string, value *string) {
	Line(ctx, func() {
		ui.Column(ctx).Basis(0).Grow(1).Children(func() { field.Input(ctx, value, field.InputProps{Size: theme.Large, Placeholder: hint}) })
		if *value != "" {
			Button(ctx, "清空", func() { *value = "" })
		}
	})
}

func Divider(ctx *ui.Context) {
	ui.Box(ctx).FillWidth().Height(1).Background(theme.TokensOf(ctx).TextSecondary.Alpha(.15))
}

func Section(ctx *ui.Context, title, detail string) {
	ui.Column(ctx).FillWidth().Gap(4).Children(func() {
		Heading(ctx, title)
		if detail != "" {
			Caption(ctx, detail)
		}
	})
}

func Tag(ctx *ui.Context, label string, ink ui.Color) {
	ui.Box(ctx).Padding(4, 8).Radius(7).Background(ink.Alpha(.12)).Children(func() {
		ui.Text(ctx, label).FontSize(12).FontWeight(600).SingleLine().TextColor(ink)
	})
}

func Action(ctx *ui.Context, icon *ui.SVG, label string, primary, stretch bool, click func()) {
	t := theme.TokensOf(ctx)
	ink, bg := t.Text, t.BgContainerSecondary
	if primary {
		ink, bg = t.PrimaryForeground, t.Primary
	}
	b := ui.ButtonBase(ctx).Height(42).Radius(13).Gap(6).Center().Cursor(ui.CursorPointer)
	if stretch {
		b.Basis(0).MinWidth(0).Grow(1)
	} else {
		b.Padding(0, 11)
	}
	if b.Hovered() || b.Pressed() {
		b.Border(1, t.Primary)
	}
	b.Background(bg).Children(func() {
		ui.Icon(ctx, icon).Size(17, 17).TextColor(ink)
		ui.Text(ctx, label).SingleLine().FontSize(14).FontWeight(600).TextColor(ink)
	})
	if b.Clicked() {
		click()
		ctx.Invalidate()
	}
}

func Segment(ctx *ui.Context, label string, active bool, click func()) {
	t := theme.TokensOf(ctx)
	b := ui.ButtonBase(ctx).Height(36).Basis(0).MinWidth(0).Grow(1).Radius(10).Center().Cursor(ui.CursorPointer)
	ink := t.TextSecondary
	if active {
		ink = t.Primary
		b.Background(t.Primary.Alpha(.13))
	} else if b.Hovered() {
		b.Background(t.BgContainerSecondary)
	}
	b.Children(func() { ui.Text(ctx, label).SingleLine().FontSize(13).FontWeight(600).TextColor(ink) })
	if b.Clicked() {
		click()
		ctx.Invalidate()
	}
}

func Logomark(ctx *ui.Context) {
	t := theme.TokensOf(ctx)
	ui.Box(ctx).Size(40, 40).Radius(14).Center().Background(t.Primary).Children(func() { ui.Icon(ctx, lucide.Dog()).Size(27, 27).TextColor(t.PrimaryForeground) })
}

var ether = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#ffffff" d="M12 1L5 12l7 4 7-4zM5 13.5l7 9.5 7-9.5-7 4z"/><path fill="#c9d5ff" d="M12 1v15l7-4zM12 17.5V23l7-9.5z"/></svg>`))
var solana = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#4ce6bb" d="M5 4h17l-3 4H2z"/><path fill="#8f9dfb" d="M2 10h17l3 4H5z"/><path fill="#b78af9" d="M5 16h17l-3 4H2z"/></svg>`))

func Coin(ctx *ui.Context, symbol string, color ui.Color) {
	icon := ether
	switch symbol {
	case "BTC":
		icon = lucide.Bitcoin()
	case "SOL":
		icon = solana
		color = ui.RGBA(21, 22, 34, 1)
	case "ETH":
	default:
		Badge(ctx, symbol)
		return
	}
	ui.Box(ctx).Size(38, 38).Radius(19).Background(color).Center().Children(func() {
		ui.Icon(ctx, icon).Size(24, 24).TextColor(ui.RGBA(255, 255, 255, 1))
	})
}

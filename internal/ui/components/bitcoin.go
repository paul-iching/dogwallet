package components

import (
	"dogwallet/internal/bitcoin"
	"dogwallet/internal/model"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

// BitcoinPicker uses the same order and selection cues on every BTC surface.
func BitcoinPicker(ctx *ui.Context, acc model.AccountMeta, current string, detail func(string) string, selectAddress func(string)) {
	active, ok := acc.Bitcoin.Find(current)
	if !ok || acc.Type == model.AccountWatchOnly {
		return
	}
	t := theme.TokensOf(ctx)
	ui.Column(ctx).FillWidth().Gap(7).Children(func() {
		Line(ctx, func() {
			Label(ctx, "地址格式")
			Space(ctx)
			if acc.Type == model.AccountMnemonic {
				Caption(ctx, active.Path())
			} else {
				Caption(ctx, "同一导入私钥")
			}
		})
		for start := 0; start < len(acc.Bitcoin); start += 2 {
			Line(ctx, func() {
				for i := start; i < start+2; i++ {
					f := bitcoin.Format(i)
					addr := acc.Bitcoin[i]
					selected := active == f
					ink, bg, border := t.Text, t.BgContainer, t.TextSecondary.Alpha(.18)
					b := ui.ButtonBase(ctx).Basis(0).MinWidth(0).Grow(1).Radius(12).Padding(9, 10).Cursor(ui.CursorPointer)
					if selected {
						ink, bg, border = t.Primary, t.Primary.Alpha(.10), t.Primary.Alpha(.75)
					} else if b.Hovered() {
						bg = t.BgContainerSecondary
					}
					b.Background(bg).Border(1, border).Children(func() {
						ui.Column(ctx).FillWidth().Gap(4).Children(func() {
							Line(ctx, func() {
								ui.Text(ctx, f.Name()).SingleLine().FontSize(13).FontWeight(650).TextColor(ink)
								Space(ctx)
								if selected {
									ui.Icon(ctx, lucide.Check()).Size(14, 14).TextColor(ink)
								}
							})
							text := f.Prefix() + "…"
							if detail != nil {
								if extra := detail(addr); extra != "" {
									text += "  ·  " + extra
								}
							} else {
								text += "  ·  " + addr[max(0, len(addr)-6):]
							}
							ui.Text(ctx, text).SingleLine().FontSize(12).TextColor(t.TextSecondary)
						})
					})
					if b.Clicked() && !selected {
						selectAddress(addr)
						ctx.Invalidate()
					}
				}
			})
		}
	})
}

package pages

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

type Asset struct {
	Key, Symbol, Network     string
	Balance, Price, Change   float64
	HasChange, Loaded, Muted bool
}
type HomeTab int

const (
	Positions HomeTab = iota
	Activity
	Receipts
)

type Portfolio struct {
	BitcoinPicker     func() bool
	Tab               HomeTab
	Chart             []float64
	Updated           string
	Stale             bool
	Sync              string
	Address           string
	Pending, Received int

	Assets     []Asset
	Recent     []HistoryTxItem
	Hidden     bool
	Network    string
	Refreshing bool
}

func RenderDashboardPage(ctx *ui.Context, l *i18n.Localizer, acc model.AccountMeta, p Portfolio, selectNetwork func(string), filter func(HomeTab), toggle, refresh func(), nav func(string), detail func(HistoryTxItem)) {
	t := theme.TokensOf(ctx)
	c.Line(ctx, func() {
		avatar := ui.ButtonBase(ctx).Size(44, 46).Radius(14).Center().Cursor(ui.CursorPointer).Tooltip(l.T("security.shortcut"))
		avatar.Children(func() { c.Logomark(ctx) })
		if avatar.Clicked() {
			nav("security")
			ctx.Invalidate()
		}
		account := ui.ButtonBase(ctx).Basis(0).Grow(1).MinWidth(0).Height(46).Radius(14).AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip(l.T("accounts.switch"))
		if account.Hovered() || account.Pressed() {
			account.Background(t.Primary.Alpha(.09))
		}
		account.Children(func() {
			ui.Column(ctx).Basis(0).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(3).Children(func() {
					ui.Text(ctx, acc.Name).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(14).FontWeight(600).TextColor(t.Primary)
					ui.Icon(ctx, lucide.ChevronDown()).Size(15, 15).TextColor(t.Primary)
				})
				title := l.T("portfolio.all")
				if p.Network != "" {
					title = p.Network
				}
				ui.Text(ctx, title).SingleLine().Ellipsis("…").FontSize(20).FontWeight(650)
			})
		})
		if account.Clicked() {
			nav("accounts")
			ctx.Invalidate()
		}
		c.Action(ctx, lucide.ChevronDown(), l.T("portfolio.choose"), false, false, func() { nav("networks") })
		c.IconButton(ctx, l.T("wallet.lock_now"), lucide.LockKeyhole(), func() { nav("lock_now") })
	})
	if p.Network != "" {
		c.Button(ctx, "← "+l.T("portfolio.all"), func() { selectNetwork("") })
	}
	if p.BitcoinPicker != nil && p.BitcoinPicker() {
		return
	}
	var total float64
	priced := 0
	for _, a := range p.Assets {
		if a.Loaded && a.Price > 0 {
			total += a.Balance * a.Price
			priced++
		}
	}
	ui.Column(ctx).FillWidth().Padding(16).Gap(12).Radius(22).LinearGradient(ui.LinearGradient{From: t.BgContainer.Mix(t.Primary, .115), To: t.BgContainer, Angle: 155}).Border(1, t.Primary.Alpha(.20)).Children(func() {
		c.Line(ctx, func() {
			ui.Column(ctx).Grow(1).MinWidth(0).Gap(3).Children(func() {
				c.Line(ctx, func() {
					if p.BitcoinPicker != nil && acc.Bitcoin[0] != "" {
						c.Caption(ctx, "当前地址估值 · USD")
					} else {
						c.Caption(ctx, l.T("home.total"))
					}
					label, eye := "home.hide", lucide.EyeOff()
					if p.Hidden {
						label, eye = "home.show", lucide.Eye()
					}
					c.IconButton(ctx, l.T(label), eye, toggle)
				})
				value := "—"
				if priced > 0 {
					value = dollars(total)
				}
				if p.Hidden {
					value = "••••••"
				}
				if len(value) > 10 {
					ui.Text(ctx, value).FontWeight(700).FontSize(23)
				} else {
					c.Balance(ctx, value)
				}
			})
			if p.Network == "" && !p.Hidden && total > 0 && total < 1e9 {
				allocation(ctx, p.Assets, total, l.T("portfolio.count"))
			}
		})
		if p.Network == "" {
			c.Line(ctx, func() {
				if total == 0 || p.Hidden {
					c.Caption(ctx, fmt.Sprintf("%s  %d", l.T("portfolio.count"), len(p.Assets)))
				}
				c.Caption(ctx, fmt.Sprintf("%s  %d", l.T("portfolio.receipts"), p.Received))
				ui.Box(ctx).Size(1, 13).Background(t.Border)
				c.Caption(ctx, fmt.Sprintf("%s  %d", l.T("portfolio.pending"), p.Pending))
			})
		} else if len(p.Assets) == 1 && p.Assets[0].Price > 0 && p.Assets[0].HasChange {
			c.Caption(ctx, fmt.Sprintf("%s   %+.2f%%", l.T("portfolio.day"), p.Assets[0].Change))
		}
		if p.Stale {
			c.Tag(ctx, l.T("home.stale"), t.Warning)
		} else if priced < len(p.Assets) && p.Refreshing {
			c.Caption(ctx, l.T("home.loading"))
		} else if priced < len(p.Assets) {
			c.Tag(ctx, l.T("home.partial"), t.Warning)
		}
		if acc.Type == model.AccountWatchOnly {
			c.Caption(ctx, l.T("home.watch"))
		}
		c.Line(ctx, func() {
			if acc.Type != model.AccountWatchOnly {
				c.Action(ctx, lucide.ArrowUpRight(), l.T("nav.send"), true, true, func() { nav("send") })
			}
			c.Action(ctx, lucide.ArrowDownLeft(), l.T("nav.receive"), false, true, func() { nav("receive") })
			chart := l.T("portfolio.chart")
			if w, _ := ctx.Size(); w < 400 {
				chart = l.T("portfolio.shortChart")
			}
			c.Action(ctx, lucide.ChartSpline(), chart, false, true, func() { nav("performance") })
		})
	})
	ui.Row(ctx).FillWidth().Gap(3).Padding(4).Radius(14).Background(t.BgContainer).Children(func() {
		for i, k := range []string{"home.assets", "home.recent", "portfolio.in"} {
			c.Segment(ctx, l.T(k), p.Tab == HomeTab(i), func() { filter(HomeTab(i)) })
		}
	})
	if p.Tab == Positions {
		c.Line(ctx, func() {
			if p.Refreshing {
				c.Caption(ctx, l.T("home.loading"))
			} else if p.Updated != "" {
				ui.Column(ctx).MinWidth(0).Gap(3).Children(func() {
					c.Label(ctx, l.T("home.market"))
					c.Caption(ctx, l.T("home.updated")+" "+p.Updated)
				})
			} else {
				c.Caption(ctx, l.T("home.market"))
			}
			c.Space(ctx)
			c.Action(ctx, lucide.SlidersHorizontal(), l.T("portfolio.manage"), false, false, func() { nav("assets") })
			if !p.Refreshing {
				c.IconButton(ctx, l.T("home.refresh"), lucide.RefreshCw(), refresh)
			}
		})
		ui.Column(ctx).FillWidth().Padding(4, 12).Radius(18).Background(t.BgContainer).Children(func() {
			skipped := 0
			for i, a := range p.Assets {
				if a.Muted {
					skipped++
					continue
				}
				if i > skipped {
					c.Divider(ctx)
				}
				row := ui.ButtonBase(ctx).FillWidth().Padding(8, 2).Gap(10).AlignItems(ui.Center).Radius(9).Cursor(ui.CursorPointer)
				if row.Hovered() {
					row.Background(ui.RGBA(128, 145, 155, 0.14))
				}
				row.Children(func() {
					c.Coin(ctx, a.Symbol, AssetColor(a.Key))
					ui.Column(ctx).Grow(1).MinWidth(0).Gap(3).Children(func() {
						c.Line(ctx, func() {
							ui.Text(ctx, a.Network).SingleLine().MinWidth(0).FontWeight(600)
							if total > 0 && a.Loaded && a.Price > 0 && !p.Hidden && p.Network == "" {
								ui.Text(ctx, fmt.Sprintf("%.1f%%", a.Balance*a.Price/total*100)).FontSize(12).TextColor(t.TextSecondary)
							}
						})
						price := "—"
						if a.Price > 0 {
							price = dollars(a.Price)

						}
						ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
							if p.Network == "" && !p.Hidden {
								ui.Box(ctx).Size(7, 7).Radius(4).Background(AssetColor(a.Key))
							}
							c.Caption(ctx, price)
							if a.HasChange && a.Price > 0 {
								ink := t.Success
								if a.Change < 0 {
									ink = t.Error
								} else if a.Change == 0 {
									ink = t.TextSecondary
								}
								ui.Text(ctx, fmt.Sprintf("%+.2f%%", a.Change)).FontSize(12).TextColor(ink)
							}
						})
					})
					amount, usd := "—", "—"
					if !a.Loaded && !p.Refreshing {
						amount = l.T("home.failed")
					}
					if a.Loaded {
						amount = strconv.FormatFloat(a.Balance, 'f', -1, 64) + " " + a.Symbol
						if a.Price > 0 {
							usd = dollars(a.Balance * a.Price)
						}
					}
					if p.Hidden {
						amount, usd = "••••", "••••"
					}
					if p.Network == "" && len(amount) > 16 && a.Loaded && !p.Hidden {
						amount = compactBalance(a.Balance) + " " + a.Symbol
					}
					ui.Column(ctx).MaxWidthPercent(48).AlignItems(ui.End).Gap(4).Children(func() {
						if usd != "—" {
							ui.Text(ctx, usd).FontSize(16).FontWeight(650)
							c.Caption(ctx, amount)
						} else {
							c.Label(ctx, amount)
						}
					})
					if p.Network == "" {
						ui.Icon(ctx, lucide.ChevronRight()).Size(14, 14).TextColor(t.TextSecondary)
					}
				})
				if row.Clicked() && p.Network == "" {
					selectNetwork(a.Key)
					ctx.Invalidate()
				}
			}
			if skipped > 0 {
				c.Caption(ctx, fmt.Sprintf(l.T("portfolio.hidden"), skipped))
			}
		})
		if p.Network != "" {

			c.Label(ctx, l.T("portfolio.address"))
			c.CodeBlock(ctx, p.Address)
		}
		if len(p.Chart) > 1 {
			c.Card(ctx, func() { c.Sparkline(ctx, p.Assets[0].Symbol+"  ·  7D  /  USD", p.Chart) })
		}
		return
	}
	if p.Sync != "" {
		c.Caption(ctx, p.Sync)
	}
	if p.Tab == Receipts {
		c.Note(ctx, l.T("portfolio.note"))
	}
	if len(p.Recent) == 0 {
		if p.Tab == Receipts {
			c.Caption(ctx, l.T("portfolio.empty"))
		} else {
			c.Caption(ctx, l.T("home.empty"))
		}
	} else {
		c.Card(ctx, func() {
			for i, tx := range p.Recent {
				if i > 0 {
					c.Divider(ctx)
				}
				row := ui.ButtonBase(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer)
				row.Children(func() {
					ui.Column(ctx).Grow(1).MinWidth(0).Children(func() { TxSummary(ctx, tx, p.Hidden) })
					ui.Icon(ctx, lucide.ChevronRight()).Size(16, 16).TextColor(t.TextSecondary)
				})
				if row.Clicked() {
					detail(tx)
					ctx.Invalidate()
				}
			}
		})
	}
}

func RenderTools(ctx *ui.Context, l *i18n.Localizer, current string, nav func(string)) {
	switch current {
	case "network", "networks", "assets", "performance", "receive":
		current = "dashboard"
	case "wc":
		current = "settings"
	}
	c.Line(ctx, func() {
		for _, item := range []struct {
			key  string
			icon *ui.SVG
		}{{"dashboard", lucide.Wallet()}, {"history", lucide.History()}, {"contacts", lucide.ContactRound()}, {"security", lucide.ShieldCheck()}, {"settings", lucide.Settings2()}} {
			c.Tool(ctx, l.T("nav."+item.key), item.icon, current == item.key, func() { nav(item.key) })
		}
	})
}

func dollars(amount float64) string {
	whole, frac, _ := strings.Cut(fmt.Sprintf("%.2f", amount), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return "$" + whole + "." + frac
}

func AssetColor(key string) ui.Color {
	switch key {
	case "evm_1":
		return ui.RGBA(113, 135, 242, 1)
	case "evm_8453":
		return ui.RGBA(39, 107, 234, 1)
	case "evm_42161":
		return ui.RGBA(37, 166, 197, 1)
	case "BTC":
		return ui.RGBA(244, 153, 43, 1)
	case "SOL":
		return ui.RGBA(171, 132, 247, 1)
	default:
		return ui.RGBA(65, 172, 153, 1)
	}
}

func allocation(ctx *ui.Context, assets []Asset, total float64, caption string) {
	ui.Box(ctx).Size(90, 90).Center().Draw(func(p *ui.Painter, r ui.Rect) {
		start := 0.0
		for _, a := range assets {
			if !a.Loaded || a.Balance <= 0 || a.Price <= 0 {
				continue
			}
			end := start + 2*math.Pi*a.Balance*a.Price/total
			// Round end caps need a small gap. Never exaggerate tiny allocations.
			gap := math.Min(.15, (end-start)*.48)
			steps := max(1, int(math.Ceil((end-start)*18)))
			points := make([][2]float32, steps+1)
			for i := range points {
				angle := start + gap + (end-start-2*gap)*float64(i)/float64(steps)
				points[i] = [2]float32{r.X + 45 + 39*float32(math.Sin(angle)), r.Y + 45 - 39*float32(math.Cos(angle))}
			}
			if end-start > .04 {
				p.StrokePolyline(points, 9, AssetColor(a.Key))
			}
			start = end
		}
	}).Children(func() {
		ui.Column(ctx).Center().Children(func() { c.Heading(ctx, strconv.Itoa(len(assets))); c.Caption(ctx, caption) })
	})
}

func compactBalance(n float64) string {
	if n > 0 && n < 0.000001 {
		return "<0.000001"
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(n, 'f', 6, 64), "0"), ".")
}

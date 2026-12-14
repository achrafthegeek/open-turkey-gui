package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// tray keeps the tray icon and menu in sync with the daemon status.
type tray struct {
	app  *application.App
	gui  *GUI
	icon *application.SystemTray

	mu       sync.Mutex
	lastSig  string
	lastIcon iconState
}

func newTray(app *application.App, gui *GUI) *tray {
	t := &tray{app: app, gui: gui, icon: app.SystemTray.New(), lastIcon: -1}
	t.icon.SetIcon(trayIconPNG(iconIdle))
	t.icon.SetLabel("Open Turkey") // item title (on Linux, the tooltip title)
	t.icon.SetTooltip("Nothing blocked")
	t.icon.OnClick(gui.ShowWindow)
	t.icon.SetMenu(t.buildMenu(StatusEvent{}))
	return t
}

// quickDurations are the tray's "Quick start" options.
var quickDurations = []struct {
	label string
	dur   time.Duration
}{
	{"Until stopped", 0},
	{"25 minutes", 25 * time.Minute},
	{"1 hour", time.Hour},
	{"2 hours", 2 * time.Hour},
}

// update rebuilds the menu only when something visible changed (remaining
// time is rounded to minutes, so this happens at most once a minute).
func (t *tray) update(ev StatusEvent) {
	state := iconIdle
	var activeNames []string
	if ev.Status != nil {
		for _, b := range ev.Status.Blocks {
			if !b.Active {
				continue
			}
			activeNames = append(activeNames, model.DisplayName(b.Name))
			if state == iconIdle {
				state = iconActive
			}
			if b.Locked {
				state = iconLocked
			}
		}
	}
	if !ev.Connected {
		state = iconOffline
	}

	sig := menuSignature(ev)

	t.mu.Lock()
	changedIcon := state != t.lastIcon
	changedMenu := sig != t.lastSig
	t.lastIcon, t.lastSig = state, sig
	t.mu.Unlock()

	if changedIcon {
		t.icon.SetIcon(trayIconPNG(state))
	}
	if changedMenu {
		tip := "Nothing blocked"
		switch {
		case !ev.Connected:
			tip = "Service not running"
		case len(activeNames) > 0:
			tip = "Blocking: " + strings.Join(activeNames, ", ")
		}
		t.icon.SetTooltip(tip)
		t.icon.SetMenu(t.buildMenu(ev))
	}
}

func menuSignature(ev StatusEvent) string {
	if !ev.Connected || ev.Status == nil {
		return fmt.Sprintf("offline:%v", ev.Connected)
	}
	var sb strings.Builder
	for _, b := range ev.Status.Blocks {
		fmt.Fprintf(&sb, "%s|%v|%v|%d|%d|%d|%s;", b.Name, b.Active, b.Locked, b.SiteCount, b.AppCount, b.YouTubeCount,
			remaining(b.ExpiresAt, ev.Status.Now))
	}
	return sb.String()
}

func (t *tray) buildMenu(ev StatusEvent) *application.Menu {
	m := t.app.NewMenu()

	switch {
	case !ev.Connected:
		m.Add("Service not running").SetEnabled(false)
		m.Add("Run: sudo systemctl start open-turkey").SetEnabled(false)
	case ev.Status == nil:
		m.Add("Connecting…").SetEnabled(false)
	default:
		blocks := append([]model.BlockSummary(nil), ev.Status.Blocks...)
		sort.Slice(blocks, func(i, j int) bool { return blocks[i].Name < blocks[j].Name })

		var active, startable []model.BlockSummary
		for _, b := range blocks {
			if b.Active {
				active = append(active, b)
			} else if b.SiteCount+b.AppCount+b.YouTubeCount > 0 {
				startable = append(startable, b)
			}
		}

		if len(active) == 0 {
			m.Add("Nothing is blocked").SetEnabled(false)
		}
		for _, b := range active {
			b := b
			label := "● " + model.DisplayName(b.Name)
			if b.Locked {
				label += "  🔒"
			}
			if r := remaining(b.ExpiresAt, ev.Status.Now); r != "" {
				label += "  — " + r + " left"
			}
			m.Add(label).OnClick(func(*application.Context) { t.gui.openBlock(b.Name) })
		}

		if len(startable) > 0 {
			m.AddSeparator()
			qs := m.AddSubmenu("Quick start")
			for _, b := range startable {
				b := b
				sub := qs.AddSubmenu(model.DisplayName(b.Name))
				for _, q := range quickDurations {
					q := q
					sub.Add(q.label).OnClick(func(*application.Context) {
						go t.run(func(ctx context.Context) error {
							return t.gui.c.Start(ctx, b.Name, model.StartRequest{DurationSec: int(q.dur / time.Second)})
						})
					})
				}
			}
		}

		var stoppable []model.BlockSummary
		for _, b := range active {
			if !b.Locked {
				stoppable = append(stoppable, b)
			}
		}
		if len(stoppable) > 0 {
			st := m.AddSubmenu("Stop")
			for _, b := range stoppable {
				b := b
				st.Add(model.DisplayName(b.Name)).OnClick(func(*application.Context) {
					go t.run(func(ctx context.Context) error { return t.gui.c.Stop(ctx, b.Name) })
				})
			}
		}
	}

	m.AddSeparator()
	m.Add("Open Open Turkey").OnClick(func(*application.Context) { t.gui.ShowWindow() })
	m.Add("Quit").OnClick(func(*application.Context) { t.gui.Quit() })
	return m
}

// run executes a tray action; errors are shown in the window.
func (t *tray) run(fn func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := fn(ctx); err != nil {
		t.gui.notify(err)
	}
	t.gui.pokeRefresh()
}

// remaining formats the time left ("1h 20m", "45m", "<1m").
func remaining(exp *time.Time, now time.Time) string {
	if exp == nil {
		return ""
	}
	d := exp.Sub(now)
	if d < time.Minute {
		return "<1m"
	}
	d = d.Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %02dm", h, m)
}

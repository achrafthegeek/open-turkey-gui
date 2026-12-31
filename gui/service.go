package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/pkg/apps"
	"github.com/achrafthegeek/open-turkey-gui/pkg/client"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// pollInterval is how often the GUI polls the daemon.
const pollInterval = 2 * time.Second

// StatusEvent is sent to the frontend ("status" event) on every poll.
type StatusEvent struct {
	Connected bool          `json:"connected"`
	Status    *model.Status `json:"status,omitempty"`
	Error     string        `json:"error,omitempty"`
}

// GUI is the service exposed to the frontend. Each exported method becomes a
// call available in JavaScript ("main.GUI.<Method>").
type GUI struct {
	c   *client.Client
	app *application.App
	win *application.WebviewWindow

	tray *tray

	mu   sync.Mutex
	last StatusEvent
	poke chan struct{}
}

// NewGUI creates the service.
func NewGUI(c *client.Client) *GUI {
	return &GUI{c: c, poke: make(chan struct{}, 1)}
}

func (g *GUI) attach(app *application.App, win *application.WebviewWindow) {
	g.app, g.win = app, win
	g.tray = newTray(app, g)
}

// ServiceStartup starts the daemon polling loop.
func (g *GUI) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go g.pollLoop(ctx)
	return nil
}

func (g *GUI) pollLoop(ctx context.Context) {
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		g.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-g.poke:
		}
	}
}

// refresh polls the daemon, emits the "status" event and updates the tray.
func (g *GUI) refresh(ctx context.Context) StatusEvent {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	ev := StatusEvent{}
	st, err := g.c.Status(cctx)
	if err != nil {
		ev.Error = err.Error()
		ev.Connected = !errors.Is(err, client.ErrUnavailable)
	} else {
		ev.Connected = true
		ev.Status = &st
	}

	g.mu.Lock()
	g.last = ev
	g.mu.Unlock()

	if g.app != nil {
		g.app.Event.Emit("status", ev)
	}
	if g.tray != nil {
		g.tray.update(ev)
	}
	return ev
}

// pokeRefresh requests an immediate poll (after an action).
func (g *GUI) pokeRefresh() {
	select {
	case g.poke <- struct{}{}:
	default:
	}
}

func (g *GUI) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// after requests a status refresh following an action and passes err through.
func (g *GUI) after(err error) error {
	g.pokeRefresh()
	return err
}

// ============================================================================
// Methods exposed to the frontend
// ============================================================================

// Refresh polls the daemon now and returns the status.
func (g *GUI) Refresh() StatusEvent {
	return g.refresh(context.Background())
}

// GetBlock returns a block's details.
func (g *GUI) GetBlock(name string) (model.Block, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.GetBlock(ctx, name)
}

// CreateBlock creates an empty block.
func (g *GUI) CreateBlock(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.CreateBlock(ctx, name))
}

// RemoveBlock deletes an inactive block.
func (g *GUI) RemoveBlock(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveBlock(ctx, name))
}

// AddSites adds domains to a block.
func (g *GUI) AddSites(name string, domains []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddSites(ctx, name, domains))
}

// RemoveSites removes domains from a block.
func (g *GUI) RemoveSites(name string, domains []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveSites(ctx, name, domains))
}

// AddApps adds process names to a block.
func (g *GUI) AddApps(name string, procs []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddApps(ctx, name, procs))
}

// RemoveApps removes process names from a block.
func (g *GUI) RemoveApps(name string, procs []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveApps(ctx, name, procs))
}

// AddYouTube adds YouTube rules (pkg/model.YouTubeRules) to a block.
func (g *GUI) AddYouTube(name string, rules []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddYouTube(ctx, name, rules))
}

// RemoveYouTube removes YouTube rules from a block (refused while locked).
func (g *GUI) RemoveYouTube(name string, rules []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveYouTube(ctx, name, rules))
}

// AddRedirectURLs adds places to go to when a blocked website is opened.
func (g *GUI) AddRedirectURLs(urls []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddRedirectURLs(ctx, urls))
}

// RemoveRedirectURLs removes URLs from the redirect list.
func (g *GUI) RemoveRedirectURLs(urls []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveRedirectURLs(ctx, urls))
}

// SetRedirectRandom picks a random URL each time instead of going in order.
func (g *GUI) SetRedirectRandom(random bool) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.SetRedirectRandom(ctx, random))
}

// Start activates a block.
func (g *GUI) Start(name string, opts model.StartRequest) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.Start(ctx, name, opts))
}

// Stop deactivates an unlocked block.
func (g *GUI) Stop(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.Stop(ctx, name))
}

// NewChallenge requests a typing challenge from the daemon.
func (g *GUI) NewChallenge(name string) (model.Challenge, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.NewChallenge(ctx, name)
}

// Unlock submits the typed text for the challenge.
func (g *GUI) Unlock(name, challengeID, input string) (model.UnlockResult, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	res, err := g.c.Unlock(ctx, name, challengeID, input)
	g.pokeRefresh()
	return res, err
}

// Schedules lists the schedules.
func (g *GUI) Schedules() ([]model.Schedule, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.Schedules(ctx)
}

// CreateSchedule creates a schedule.
func (g *GUI) CreateSchedule(s model.Schedule) (model.Schedule, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	out, err := g.c.CreateSchedule(ctx, s)
	return out, g.after(err)
}

// DeleteSchedule removes a schedule.
func (g *GUI) DeleteSchedule(id int64) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.DeleteSchedule(ctx, id))
}

// NewScheduleChallenge requests the typing challenge that removes a locked schedule.
func (g *GUI) NewScheduleChallenge(id int64) (model.Challenge, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.NewScheduleChallenge(ctx, id)
}

// UnlockSchedule submits the typed text; on success the schedule is removed.
func (g *GUI) UnlockSchedule(id int64, challengeID, input string) (model.UnlockResult, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	res, err := g.c.UnlockSchedule(ctx, id, challengeID, input)
	g.pokeRefresh()
	return res, err
}

// RunningApps lists the user's processes (for the app picker).
func (g *GUI) RunningApps() ([]apps.App, error) {
	return apps.Running()
}

// InstalledApps lists installed applications (for the app picker).
func (g *GUI) InstalledApps() ([]apps.App, error) {
	return apps.Installed()
}

// ShowWindow brings the main window to the front.
func (g *GUI) ShowWindow() {
	if g.win == nil {
		return
	}
	g.win.Show()
	g.win.UnMinimise()
	g.win.Focus()
}

// Quit exits the GUI (blocking continues: the daemon does the blocking).
func (g *GUI) Quit() {
	if g.app != nil {
		g.app.Quit()
	}
}

// openBlock shows the window on a block's page (used by the tray).
func (g *GUI) openBlock(name string) {
	g.ShowWindow()
	if g.app != nil {
		g.app.Event.Emit("navigate", map[string]string{"block": name})
	}
}

// notify shows an error message in the window (used by the tray).
func (g *GUI) notify(err error) {
	g.ShowWindow()
	if g.app != nil {
		g.app.Event.Emit("toast", map[string]any{"error": string(marshalError(err))})
	}
}

package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/brunodcdo/open-turkey/pkg/apps"
	"github.com/brunodcdo/open-turkey/pkg/client"
	"github.com/brunodcdo/open-turkey/pkg/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// pollInterval é a frequência com que a GUI consulta o daemon.
const pollInterval = 2 * time.Second

// StatusEvent é enviado ao frontend (evento "status") a cada consulta.
type StatusEvent struct {
	Connected bool          `json:"connected"`
	Status    *model.Status `json:"status,omitempty"`
	Error     string        `json:"error,omitempty"`
}

// GUI é o serviço exposto ao frontend. Cada método público vira uma chamada
// disponível em JavaScript ("main.GUI.<Método>").
type GUI struct {
	c   *client.Client
	app *application.App
	win *application.WebviewWindow

	tray *tray

	mu   sync.Mutex
	last StatusEvent
	poke chan struct{}
}

// NewGUI cria o serviço.
func NewGUI(c *client.Client) *GUI {
	return &GUI{c: c, poke: make(chan struct{}, 1)}
}

func (g *GUI) attach(app *application.App, win *application.WebviewWindow) {
	g.app, g.win = app, win
	g.tray = newTray(app, g)
}

// ServiceStartup inicia o laço de consulta ao daemon.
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

// refresh consulta o daemon, publica o evento "status" e atualiza a bandeja.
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

// pokeRefresh pede uma nova consulta imediata (após uma ação).
func (g *GUI) pokeRefresh() {
	select {
	case g.poke <- struct{}{}:
	default:
	}
}

func (g *GUI) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// after executa uma ação e pede atualização do status.
func (g *GUI) after(err error) error {
	g.pokeRefresh()
	return err
}

// ============================================================================
// Métodos expostos ao frontend
// ============================================================================

// Refresh consulta o daemon agora e devolve o status.
func (g *GUI) Refresh() StatusEvent {
	return g.refresh(context.Background())
}

// GetBlock devolve os detalhes de um bloco.
func (g *GUI) GetBlock(name string) (model.Block, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.GetBlock(ctx, name)
}

// CreateBlock cria um bloco vazio.
func (g *GUI) CreateBlock(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.CreateBlock(ctx, name))
}

// RemoveBlock apaga um bloco inativo.
func (g *GUI) RemoveBlock(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveBlock(ctx, name))
}

// AddSites adiciona domínios a um bloco.
func (g *GUI) AddSites(name string, domains []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddSites(ctx, name, domains))
}

// RemoveSites remove domínios de um bloco.
func (g *GUI) RemoveSites(name string, domains []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveSites(ctx, name, domains))
}

// AddApps adiciona processos a um bloco.
func (g *GUI) AddApps(name string, procs []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.AddApps(ctx, name, procs))
}

// RemoveApps remove processos de um bloco.
func (g *GUI) RemoveApps(name string, procs []string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.RemoveApps(ctx, name, procs))
}

// Start ativa um bloco.
func (g *GUI) Start(name string, opts model.StartRequest) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.Start(ctx, name, opts))
}

// Stop desativa um bloco não travado.
func (g *GUI) Stop(name string) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.Stop(ctx, name))
}

// NewChallenge pede um desafio de digitação ao daemon.
func (g *GUI) NewChallenge(name string) (model.Challenge, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.NewChallenge(ctx, name)
}

// Unlock envia o texto digitado para o desafio.
func (g *GUI) Unlock(name, challengeID, input string) (model.UnlockResult, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	res, err := g.c.Unlock(ctx, name, challengeID, input)
	g.pokeRefresh()
	return res, err
}

// Schedules lista os agendamentos.
func (g *GUI) Schedules() ([]model.Schedule, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.c.Schedules(ctx)
}

// CreateSchedule cria um agendamento.
func (g *GUI) CreateSchedule(s model.Schedule) (model.Schedule, error) {
	ctx, cancel := g.ctx()
	defer cancel()
	out, err := g.c.CreateSchedule(ctx, s)
	return out, g.after(err)
}

// DeleteSchedule remove um agendamento.
func (g *GUI) DeleteSchedule(id int64) error {
	ctx, cancel := g.ctx()
	defer cancel()
	return g.after(g.c.DeleteSchedule(ctx, id))
}

// RunningApps lista os processos do usuário (para o seletor de apps).
func (g *GUI) RunningApps() ([]apps.App, error) {
	return apps.Running()
}

// InstalledApps lista os aplicativos instalados (para o seletor de apps).
func (g *GUI) InstalledApps() ([]apps.App, error) {
	return apps.Installed()
}

// ShowWindow traz a janela principal para frente.
func (g *GUI) ShowWindow() {
	if g.win == nil {
		return
	}
	g.win.Show()
	g.win.UnMinimise()
	g.win.Focus()
}

// Quit encerra a GUI (o bloqueio continua: quem bloqueia é o daemon).
func (g *GUI) Quit() {
	if g.app != nil {
		g.app.Quit()
	}
}

// openBlock mostra a janela já na tela de um bloco (usado pela bandeja).
func (g *GUI) openBlock(name string) {
	g.ShowWindow()
	if g.app != nil {
		g.app.Event.Emit("navigate", map[string]string{"block": name})
	}
}

// notify mostra uma mensagem de erro na janela (usado pela bandeja).
func (g *GUI) notify(err error) {
	g.ShowWindow()
	if g.app != nil {
		g.app.Event.Emit("toast", map[string]any{"error": string(marshalError(err))})
	}
}

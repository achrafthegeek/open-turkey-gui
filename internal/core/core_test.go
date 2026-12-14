package core

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// fakeEnforcer registra o último estado aplicado em vez de mexer no sistema.
type fakeEnforcer struct {
	domains, apps []string
	applied       bool
	applies       int
	clears        int
	ensures       int
}

func (f *fakeEnforcer) Apply(d, a []string) error {
	f.domains, f.apps, f.applied = d, a, true
	f.applies++
	return nil
}
func (f *fakeEnforcer) Ensure(d, a []string) error {
	f.domains, f.apps, f.applied = d, a, true
	f.ensures++
	return nil
}
func (f *fakeEnforcer) Clear() error {
	f.domains, f.apps, f.applied = nil, nil, false
	f.clears++
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestService(t *testing.T) (*Service, *fakeEnforcer, *clock) {
	t.Helper()
	database, err := db.OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	enf := &fakeEnforcer{}
	svc := New(database, enf)
	c := &clock{t: time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)} // segunda-feira
	svc.now = c.now
	return svc, enf, c
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code model.ErrorCode) {
	t.Helper()
	if got := CodeOf(err); got != code {
		t.Fatalf("erro = %v (código %q), want código %q", err, got, code)
	}
}

func TestStartStop(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("social"))
	wantCode(t, svc.CreateBlock("social"), model.ErrAlreadyExists)

	wantCode(t, svc.Start("social", model.StartRequest{}), model.ErrEmptyBlock)
	wantCode(t, svc.Start("nope", model.StartRequest{}), model.ErrNotFound)

	must(t, svc.AddSites("social", []string{"https://www.YouTube.com/watch?v=1", "reddit.com"}))
	must(t, svc.AddApps("social", []string{"discord"}))
	b, err := svc.GetBlock("social")
	must(t, err)
	if !reflect.DeepEqual(b.Sites, []string{"reddit.com", "www.youtube.com"}) {
		t.Fatalf("sites = %v", b.Sites)
	}
	if enf.applies != 0 {
		t.Fatal("bloco inativo não deveria aplicar camadas")
	}

	must(t, svc.Start("social", model.StartRequest{}))
	if !enf.applied || len(enf.domains) != 2 || len(enf.apps) != 1 {
		t.Fatalf("enforcer = %+v", enf)
	}
	wantCode(t, svc.Start("social", model.StartRequest{}), model.ErrAlreadyActive)
	wantCode(t, svc.RemoveBlock("social"), model.ErrBlockActive)

	// Adicionar site num bloco ativo reaplica na hora.
	must(t, svc.AddSites("social", []string{"x.com"}))
	if len(enf.domains) != 3 {
		t.Fatalf("domínios após add = %v", enf.domains)
	}

	must(t, svc.Stop("social"))
	if enf.applied {
		t.Fatal("camadas deveriam ter sido removidas")
	}
	wantCode(t, svc.Stop("social"), model.ErrNotActive)
	must(t, svc.RemoveBlock("social"))
}

func TestLockAndUnlock(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"example.com"}))

	_, err := svc.NewChallenge("b")
	wantCode(t, err, model.ErrNotActive)

	must(t, svc.Start("b", model.StartRequest{Lock: true, LockChars: 10}))
	wantCode(t, svc.Stop("b"), model.ErrLocked)

	ch, err := svc.NewChallenge("b")
	must(t, err)
	if len(ch) != 10 {
		t.Fatalf("len(challenge) = %d", len(ch))
	}

	// Desafio de tamanho errado é recusado.
	_, err = svc.Unlock("b", "x", "x")
	wantCode(t, err, model.ErrChallengeFailed)

	res, err := svc.Unlock("b", ch, "wrong")
	must(t, err)
	if res.OK {
		t.Fatal("unlock com texto errado deveria falhar")
	}
	if st, _ := svc.GetBlock("b"); !st.Active || !st.Locked {
		t.Fatal("bloco deveria continuar ativo e travado")
	}

	res, err = svc.Unlock("b", ch, ch)
	must(t, err)
	if !res.OK {
		t.Fatalf("unlock correto falhou: %+v", res)
	}
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("bloco deveria estar inativo")
	}
	if enf.applied {
		t.Fatal("camadas deveriam ter sido removidas")
	}

	// Lock sem lockChars usa o padrão.
	must(t, svc.Start("b", model.StartRequest{Lock: true}))
	if st, _ := svc.GetBlock("b"); st.LockChars != 300 {
		t.Fatalf("lockChars = %d", st.LockChars)
	}
	_, err = svc.NewChallenge("nope")
	wantCode(t, err, model.ErrNotFound)
}

func TestRemoveLastItemDeactivates(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	must(t, svc.Start("b", model.StartRequest{Lock: true, LockChars: 5}))

	wantCode(t, svc.RemoveSites("b", []string{"missing.com"}), model.ErrNotFound)
	must(t, svc.RemoveSites("b", []string{"a.com"}))
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("bloco vazio deveria ser desativado")
	}
	if enf.applied {
		t.Fatal("camadas deveriam ter sido removidas")
	}
}

func TestTimerExpires(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	wantCode(t, svc.Start("b", model.StartRequest{DurationSec: -1}), model.ErrInvalid)
	must(t, svc.Start("b", model.StartRequest{DurationSec: 60}))

	st, _ := svc.GetBlock("b")
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(c.t.Add(time.Minute)) {
		t.Fatalf("expiresAt = %v", st.ExpiresAt)
	}

	c.t = c.t.Add(30 * time.Second)
	ev, err := svc.Enforce()
	must(t, err)
	if len(ev) != 0 || !enf.applied {
		t.Fatalf("antes do prazo: eventos=%v applied=%v", ev, enf.applied)
	}

	c.t = c.t.Add(31 * time.Second)
	ev, err = svc.Enforce()
	must(t, err)
	if len(ev) != 1 {
		t.Fatalf("eventos = %v", ev)
	}
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("bloco deveria ter expirado")
	}
	if enf.applied {
		t.Fatal("camadas deveriam ter sido removidas")
	}
}

func TestScheduleActivatesOncePerWindow(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("work"))
	must(t, svc.AddSites("work", []string{"a.com"}))

	_, err := svc.CreateSchedule(model.Schedule{Block: "work", Days: 0, StartMin: 0, EndMin: 60})
	wantCode(t, err, model.ErrInvalid)
	_, err = svc.CreateSchedule(model.Schedule{Block: "work", Days: model.Monday, StartMin: 60, EndMin: 60})
	wantCode(t, err, model.ErrInvalid)
	_, err = svc.CreateSchedule(model.Schedule{Block: "nope", Days: model.Monday, StartMin: 0, EndMin: 60})
	wantCode(t, err, model.ErrNotFound)

	// Segunda 09:00–17:00; o relógio está em segunda 10:00.
	id, err := svc.CreateSchedule(model.Schedule{
		Block: "work", Days: model.Weekdays, StartMin: 9 * 60, EndMin: 17 * 60, Locked: true,
	})
	must(t, err)

	_, err = svc.Enforce()
	must(t, err)
	st, _ := svc.GetBlock("work")
	if !st.Active || !st.Locked || st.LockChars != 300 {
		t.Fatalf("bloco deveria estar ativo e travado: %+v", st)
	}
	wantEnd := time.Date(2026, 12, 14, 17, 0, 0, 0, time.Local)
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(wantEnd) {
		t.Fatalf("expiresAt = %v, want %v", st.ExpiresAt, wantEnd)
	}
	if !enf.applied {
		t.Fatal("camadas deveriam estar aplicadas")
	}

	// Usuário destrava no meio da janela: não deve religar.
	ch, _ := svc.NewChallenge("work")
	if _, err := svc.Unlock("work", ch, ch); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	_, err = svc.Enforce()
	must(t, err)
	if st, _ := svc.GetBlock("work"); st.Active {
		t.Fatal("agendamento não deveria religar na mesma janela")
	}

	// Fim da janela, e na terça 09:00 dispara de novo.
	c.t = time.Date(2026, 12, 15, 9, 0, 0, 0, time.Local)
	_, err = svc.Enforce()
	must(t, err)
	if st, _ := svc.GetBlock("work"); !st.Active {
		t.Fatal("agendamento deveria ativar na janela seguinte")
	}

	scs, err := svc.ListSchedules()
	must(t, err)
	if len(scs) != 1 || scs[0].ID != id || scs[0].Days != model.Weekdays {
		t.Fatalf("schedules = %+v", scs)
	}
	must(t, svc.DeleteSchedule(id))
	wantCode(t, svc.DeleteSchedule(id), model.ErrNotFound)
}

func TestScheduleExtendsTimer(t *testing.T) {
	svc, _, c := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	must(t, svc.Start("b", model.StartRequest{DurationSec: 600}))

	_, err := svc.CreateSchedule(model.Schedule{Block: "b", Days: model.AllDays, StartMin: 9 * 60, EndMin: 12 * 60})
	must(t, err)
	_, err = svc.Enforce()
	must(t, err)
	st, _ := svc.GetBlock("b")
	want := time.Date(c.t.Year(), c.t.Month(), c.t.Day(), 12, 0, 0, 0, time.Local)
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want %v", st.ExpiresAt, want)
	}
}

func TestCurrentWindow(t *testing.T) {
	loc := time.Local
	fri := time.Date(2026, 12, 18, 0, 0, 0, 0, loc) // sexta
	at := func(day time.Time, h, m int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
	}
	sat := fri.AddDate(0, 0, 1)

	tests := []struct {
		name               string
		days, start, end   int
		now                time.Time
		ok                 bool
		wantStart, wantEnd time.Time
	}{
		{"dentro", model.Friday, 9 * 60, 17 * 60, at(fri, 10, 0), true, at(fri, 9, 0), at(fri, 17, 0)},
		{"início inclusivo", model.Friday, 9 * 60, 17 * 60, at(fri, 9, 0), true, at(fri, 9, 0), at(fri, 17, 0)},
		{"fim exclusivo", model.Friday, 9 * 60, 17 * 60, at(fri, 17, 0), false, time.Time{}, time.Time{}},
		{"dia errado", model.Monday, 9 * 60, 17 * 60, at(fri, 10, 0), false, time.Time{}, time.Time{}},
		{"meia-noite antes", model.Friday, 22 * 60, 6 * 60, at(fri, 23, 0), true, at(fri, 22, 0), at(sat, 6, 0)},
		{"meia-noite depois", model.Friday, 22 * 60, 6 * 60, at(sat, 5, 59), true, at(fri, 22, 0), at(sat, 6, 0)},
		{"meia-noite fora", model.Friday, 22 * 60, 6 * 60, at(sat, 6, 0), false, time.Time{}, time.Time{}},
		{"sábado não marcado", model.Friday, 22 * 60, 6 * 60, at(sat, 23, 0), false, time.Time{}, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e, ok := CurrentWindow(tt.days, tt.start, tt.end, tt.now)
			if ok != tt.ok || !s.Equal(tt.wantStart) || !e.Equal(tt.wantEnd) {
				t.Fatalf("got (%v, %v, %v), want (%v, %v, %v)", s, e, ok, tt.wantStart, tt.wantEnd, tt.ok)
			}
		})
	}
}

func TestParseDays(t *testing.T) {
	tests := map[string]int{
		"mon-fri":     model.Weekdays,
		"weekend":     model.Weekend,
		"all":         model.AllDays,
		"mon,wed,fri": model.Monday | model.Wednesday | model.Friday,
		"fri-mon":     model.Friday | model.Saturday | model.Sunday | model.Monday,
		"Sun":         model.Sunday,
	}
	for in, want := range tests {
		got, err := ParseDays(in)
		if err != nil || got != want {
			t.Errorf("ParseDays(%q) = %b, %v; want %b", in, got, err, want)
		}
	}
	if _, err := ParseDays("funday"); err == nil {
		t.Error("esperava erro para dia inválido")
	}
	if FormatDays(model.Weekdays) != "mon-fri" || FormatDays(model.Monday|model.Friday) != "mon,fri" {
		t.Error("FormatDays inesperado")
	}
}

func TestValidateAppName(t *testing.T) {
	for _, bad := range []string{"", "a", "vi", "turkey", "open-turkey-bin", "daemon", "plasma", "shell", "kwin"} {
		if validateAppName(bad) == nil {
			t.Errorf("validateAppName(%q) deveria falhar", bad)
		}
	}
	for _, ok := range []string{"discord", "telegram-desktop", "steam", "com.discordapp.Discord", "vlc"} {
		if err := validateAppName(ok); err != nil {
			t.Errorf("validateAppName(%q) = %v", ok, err)
		}
	}
}

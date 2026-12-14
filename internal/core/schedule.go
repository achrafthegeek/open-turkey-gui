package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// ============================================================================
// Agendamentos — CRUD
// ============================================================================

// ListSchedules retorna todos os agendamentos.
func (s *Service) ListSchedules() ([]model.Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.ListSchedules()
	if err != nil {
		return nil, err
	}
	out := make([]model.Schedule, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Schedule{
			ID: r.ID, Block: r.BlockName, Days: r.Days,
			StartMin: r.StartMin, EndMin: r.EndMin,
			Locked: r.Locked, LockChars: r.LockChars,
		})
	}
	return out, nil
}

// CreateSchedule valida e grava um agendamento. Retorna o ID criado.
//
// Se a janela já estiver em andamento no momento da criação, o próximo ciclo
// do daemon ativa o bloco imediatamente.
func (s *Service) CreateSchedule(sc model.Schedule) (int64, error) {
	if sc.Days&model.AllDays == 0 || sc.Days&^model.AllDays != 0 {
		return 0, newErr(model.ErrInvalid, "selecione pelo menos um dia da semana")
	}
	if sc.StartMin < 0 || sc.StartMin >= 24*60 || sc.EndMin < 0 || sc.EndMin >= 24*60 {
		return 0, newErr(model.ErrInvalid, "horário inválido (use 00:00 a 23:59)")
	}
	if sc.StartMin == sc.EndMin {
		return 0, newErr(model.ErrInvalid, "o horário de início e de fim não podem ser iguais")
	}
	if sc.Locked {
		if sc.LockChars == 0 {
			sc.LockChars = lock.DefaultLockChars
		}
		if sc.LockChars < 1 || sc.LockChars > MaxLockChars {
			return 0, newErr(model.ErrInvalid,
				"quantidade de caracteres do desafio deve estar entre 1 e %d", MaxLockChars)
		}
	} else {
		sc.LockChars = 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.CreateSchedule(db.Schedule{
		BlockName: sc.Block, Days: sc.Days, StartMin: sc.StartMin, EndMin: sc.EndMin,
		Locked: sc.Locked, LockChars: sc.LockChars,
	})
}

// DeleteSchedule remove um agendamento. Não desativa o bloco se a janela
// estiver em andamento — o bloco segue até o fim do prazo já definido.
func (s *Service) DeleteSchedule(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.DeleteSchedule(id)
}

// ============================================================================
// Agendamentos — cálculo de janelas
// ============================================================================

// dayBit converte um time.Weekday (domingo = 0) para o bit de model.Schedule.Days
// (segunda = bit 0, ..., domingo = bit 6).
func dayBit(w time.Weekday) int {
	return 1 << ((int(w) + 6) % 7)
}

// CurrentWindow informa se "now" está dentro de uma janela do agendamento e,
// se estiver, devolve o início e o fim dessa janela.
//
// A janela pertence ao dia em que COMEÇA: um agendamento "sexta 22:00→06:00"
// cobre de sexta 22:00 até sábado 06:00, mesmo que sábado não esteja marcado.
func CurrentWindow(days, startMin, endMin int, now time.Time) (start, end time.Time, ok bool) {
	loc := now.Location()
	crosses := endMin <= startMin

	// Testamos a janela que começa hoje e, se ela atravessa a meia-noite,
	// também a que começou ontem.
	for _, offset := range []int{0, -1} {
		if offset == -1 && !crosses {
			break
		}
		y, m, d := now.AddDate(0, 0, offset).Date()
		dayStart := time.Date(y, m, d, 0, 0, 0, 0, loc)
		if days&dayBit(dayStart.Weekday()) == 0 {
			continue
		}
		start = clockOn(dayStart, startMin)
		if crosses {
			end = clockOn(dayStart.AddDate(0, 0, 1), endMin)
		} else {
			end = clockOn(dayStart, endMin)
		}
		if !now.Before(start) && now.Before(end) {
			return start, end, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// clockOn devolve o instante "minutes" minutos após a meia-noite do dia dado.
// Usamos time.Date com hora/minuto (e não Add) para respeitar o horário de verão.
func clockOn(day time.Time, minutes int) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, minutes/60, minutes%60, 0, 0, day.Location())
}

// windowKey identifica unicamente uma ocorrência de janela.
func windowKey(start time.Time) string {
	return start.Format("2006-01-02T15:04")
}

// ============================================================================
// Agendamentos e timers — ciclo do daemon
// ============================================================================

// tick processa timers vencidos e janelas de agendamento. Chamar com s.mu travado.
//
//  1. Desativa blocos cujo prazo (expires_at) passou.
//  2. Para cada agendamento cuja janela contém "now" e que ainda não foi
//     disparado nessa janela: ativa o bloco até o fim da janela.
//     Se o bloco já estiver ativo com prazo menor, estende o prazo.
//     Cada janela dispara uma única vez (last_fired): se o usuário destravar
//     o bloco no meio da janela, ele não é religado no ciclo seguinte.
//  3. Se algo mudou, reaplica as camadas.
func (s *Service) tick(now time.Time) ([]string, error) {
	var events []string
	changed := false

	expired, err := s.db.DeactivateExpired(now)
	if err != nil {
		return nil, err
	}
	for _, name := range expired {
		events = append(events, fmt.Sprintf("bloco '%s' desativado: prazo encerrado", name))
		changed = true
	}

	schedules, err := s.db.ListSchedules()
	if err != nil {
		return events, err
	}
	for _, sc := range schedules {
		start, end, ok := CurrentWindow(sc.Days, sc.StartMin, sc.EndMin, now)
		if !ok {
			continue
		}
		key := windowKey(start)
		if sc.LastFired == key {
			continue
		}

		detail, err := s.db.GetBlock(sc.BlockName)
		if err != nil {
			return events, err
		}
		switch {
		case detail.Active:
			ext, err := s.db.ExtendExpiry(sc.BlockName, end)
			if err != nil {
				return events, err
			}
			if ext {
				events = append(events, fmt.Sprintf("bloco '%s': prazo estendido até %s pelo agendamento",
					sc.BlockName, end.Format("15:04")))
				changed = true
			}
		case len(detail.Sites) == 0 && len(detail.Apps) == 0:
			events = append(events, fmt.Sprintf("agendamento do bloco '%s' ignorado: bloco vazio", sc.BlockName))
		default:
			endCopy := end
			if err := s.db.ActivateBlock(sc.BlockName, sc.Locked, sc.LockChars, &endCopy); err != nil {
				return events, err
			}
			events = append(events, fmt.Sprintf("bloco '%s' ativado pelo agendamento até %s",
				sc.BlockName, end.Format("15:04")))
			changed = true
		}

		if err := s.db.SetScheduleLastFired(sc.ID, key); err != nil {
			return events, err
		}
	}

	if changed {
		return events, s.reapply()
	}
	return events, nil
}

// ============================================================================
// Formatação (usada pelo CLI)
// ============================================================================

var dayNames = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// ParseDays converte "mon-fri", "mon,wed,fri", "weekdays", "weekend" ou "all"
// para a máscara de model.Schedule.Days.
func ParseDays(spec string) (int, error) {
	spec = strings.ToLower(strings.TrimSpace(spec))
	switch spec {
	case "all", "daily", "everyday":
		return model.AllDays, nil
	case "weekdays":
		return model.Weekdays, nil
	case "weekend":
		return model.Weekend, nil
	}
	idx := func(name string) (int, error) {
		for i, n := range dayNames {
			if name == n {
				return i, nil
			}
		}
		return 0, fmt.Errorf("dia inválido '%s' (use mon, tue, wed, thu, fri, sat, sun)", name)
	}
	mask := 0
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if a, b, isRange := strings.Cut(part, "-"); isRange {
			from, err := idx(a)
			if err != nil {
				return 0, err
			}
			to, err := idx(b)
			if err != nil {
				return 0, err
			}
			for i := from; ; i = (i + 1) % 7 {
				mask |= 1 << i
				if i == to {
					break
				}
			}
			continue
		}
		i, err := idx(part)
		if err != nil {
			return 0, err
		}
		mask |= 1 << i
	}
	if mask == 0 {
		return 0, fmt.Errorf("nenhum dia informado")
	}
	return mask, nil
}

// FormatDays converte a máscara de dias para texto curto ("mon,wed,fri").
func FormatDays(mask int) string {
	switch mask & model.AllDays {
	case model.AllDays:
		return "all"
	case model.Weekdays:
		return "mon-fri"
	case model.Weekend:
		return "sat,sun"
	}
	var parts []string
	for i, n := range dayNames {
		if mask&(1<<i) != 0 {
			parts = append(parts, n)
		}
	}
	return strings.Join(parts, ",")
}

// ParseClock converte "HH:MM" em minutos desde a meia-noite.
func ParseClock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("horário inválido '%s' (use HH:MM)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// FormatClock converte minutos desde a meia-noite em "HH:MM".
func FormatClock(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

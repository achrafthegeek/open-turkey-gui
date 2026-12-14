// Package core concentra as regras de negócio do Open Turkey.
//
// Antes, essa lógica vivia dentro dos comandos Cobra (internal/cli). Ela foi
// extraída para cá para que o CLI e a API do daemon (usada pela GUI) executem
// exatamente as mesmas regras:
//
//   - não se ativa um bloco vazio;
//   - um bloco travado recusa "stop" e só sai via desafio de digitação;
//   - um bloco ativo que fica vazio é desativado;
//   - após qualquer mudança em blocos ativos, TODAS as camadas são reaplicadas
//     (ou removidas, se nada mais estiver ativo).
//
// Service é seguro para uso concorrente: um mutex serializa as operações,
// o que importa no daemon, onde a API e o ciclo de fiscalização rodam juntos.
package core

import (
	"strings"
	"sync"
	"time"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// MaxLockChars limita o tamanho do desafio para evitar valores absurdos.
const MaxLockChars = 100000

// Service expõe as operações do Open Turkey.
type Service struct {
	db  *db.DB
	enf Enforcer
	mu  sync.Mutex

	// now permite controlar o relógio nos testes.
	now func() time.Time
}

// New cria um Service sobre um banco já aberto.
func New(database *db.DB, enf Enforcer) *Service {
	return &Service{db: database, enf: enf, now: time.Now}
}

// ============================================================================
// Consultas
// ============================================================================

// Status retorna todos os blocos com seu estado de ativação.
func (s *Service) Status() (model.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	blocks, err := s.db.ListBlocks()
	if err != nil {
		return model.Status{}, err
	}
	out := model.Status{Blocks: make([]model.BlockSummary, 0, len(blocks)), Now: s.now()}
	for _, b := range blocks {
		out.Blocks = append(out.Blocks, model.BlockSummary{
			Name:      b.Name,
			SiteCount: b.SiteCount,
			AppCount:  b.AppCount,
			Active:    b.Active,
			Locked:    b.Locked,
			LockChars: b.LockChars,
			ExpiresAt: b.ExpiresAt,
			CreatedAt: b.CreatedAt,
		})
	}
	return out, nil
}

// GetBlock retorna os detalhes completos de um bloco.
func (s *Service) GetBlock(name string) (model.Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getBlock(name)
}

func (s *Service) getBlock(name string) (model.Block, error) {
	d, err := s.db.GetBlock(name)
	if err != nil {
		return model.Block{}, err
	}
	return model.Block{
		BlockSummary: model.BlockSummary{
			Name:      d.Name,
			SiteCount: len(d.Sites),
			AppCount:  len(d.Apps),
			Active:    d.Active,
			Locked:    d.Locked,
			LockChars: d.LockChars,
			ExpiresAt: d.ExpiresAt,
			CreatedAt: d.CreatedAt,
		},
		Sites: nonNil(d.Sites),
		Apps:  nonNil(d.Apps),
	}, nil
}

// ============================================================================
// CRUD de blocos
// ============================================================================

// CreateBlock cria um bloco vazio.
func (s *Service) CreateBlock(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return newErr(model.ErrInvalid, "o nome do bloco não pode ser vazio")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.CreateBlock(name)
}

// RemoveBlock apaga um bloco inativo.
func (s *Service) RemoveBlock(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	active, err := s.db.IsBlockActive(name)
	if err != nil {
		return err
	}
	if active {
		return newErr(model.ErrBlockActive,
			"não é possível remover o bloco '%s' porque ele está ativo. Desative-o primeiro", name)
	}
	return s.db.RemoveBlock(name)
}

// AddSites adiciona domínios (normalizados) a um bloco. Se o bloco estiver
// ativo, as camadas são reaplicadas na hora.
func (s *Service) AddSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "nenhum domínio válido informado")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddSites(name, norm); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveSites remove domínios de um bloco. Permitido mesmo em blocos travados
// (remover um site não desativa o bloqueio do resto).
func (s *Service) RemoveSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "nenhum domínio válido informado")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.RemoveSites(name, norm); err != nil {
		return err
	}
	return s.afterRemoval(name)
}

// AddApps adiciona nomes de processos a um bloco.
func (s *Service) AddApps(name string, apps []string) error {
	clean := trimNonEmpty(apps)
	if len(clean) == 0 {
		return newErr(model.ErrInvalid, "nenhum processo informado")
	}
	for _, a := range clean {
		if err := validateAppName(a); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddApps(name, clean); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveApps remove nomes de processos de um bloco.
func (s *Service) RemoveApps(name string, apps []string) error {
	clean := trimNonEmpty(apps)
	if len(clean) == 0 {
		return newErr(model.ErrInvalid, "nenhum processo informado")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.RemoveApps(name, clean); err != nil {
		return err
	}
	return s.afterRemoval(name)
}

// ============================================================================
// Ciclo de vida: start / stop / unlock
// ============================================================================

// Start ativa um bloco.
func (s *Service) Start(name string, opts model.StartRequest) error {
	if opts.DurationSec < 0 {
		return newErr(model.ErrInvalid, "a duração não pode ser negativa")
	}
	lockChars := 0
	if opts.Lock {
		lockChars = opts.LockChars
		if lockChars == 0 {
			lockChars = lock.DefaultLockChars
		}
		if lockChars < 1 || lockChars > MaxLockChars {
			return newErr(model.ErrInvalid,
				"quantidade de caracteres do desafio deve estar entre 1 e %d", MaxLockChars)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if len(detail.Sites) == 0 && len(detail.Apps) == 0 {
		return newErr(model.ErrEmptyBlock,
			"bloco '%s' não tem sites nem apps configurados. Adicione com 'open-turkey block add-site' ou 'open-turkey block add-app'", name)
	}
	if detail.Active {
		return newErr(model.ErrAlreadyActive, "bloco '%s' já está ativo", name)
	}

	var expiresAt *time.Time
	if opts.DurationSec > 0 {
		t := s.now().Add(time.Duration(opts.DurationSec) * time.Second)
		expiresAt = &t
	}

	if err := s.db.ActivateBlock(name, opts.Lock, lockChars, expiresAt); err != nil {
		return err
	}
	return s.reapply()
}

// Stop desativa um bloco ativo e não travado.
func (s *Service) Stop(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if !detail.Active {
		return newErr(model.ErrNotActive, "bloco '%s' não está ativo", name)
	}
	if detail.Locked {
		return newErr(model.ErrLocked, "bloco '%s' está travado. Use 'open-turkey unlock' primeiro", name)
	}
	if err := s.db.DeactivateBlock(name); err != nil {
		return err
	}
	return s.reapply()
}

// NewChallenge gera o desafio de digitação para destravar um bloco.
// O tamanho é o definido na ativação (lock_chars).
func (s *Service) NewChallenge(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.checkLocked(name)
	if err != nil {
		return "", err
	}
	return lock.GenerateChallenge(detail.LockChars)
}

// Unlock verifica o texto digitado contra o desafio e, se estiver correto,
// desativa o bloco. Um resultado com OK=false não é erro: o bloco apenas
// permanece ativo e travado.
func (s *Service) Unlock(name, challenge, input string) (model.UnlockResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.checkLocked(name)
	if err != nil {
		return model.UnlockResult{}, err
	}
	// O desafio precisa ter o tamanho configurado na ativação; isso impede que
	// alguém "destrave" com um desafio de 1 caractere.
	if len(challenge) != detail.LockChars {
		return model.UnlockResult{}, newErr(model.ErrChallengeFailed,
			"desafio inválido para o bloco '%s'", name)
	}

	res := lock.Verify(challenge, input)
	if !res.OK {
		return res, nil
	}
	if err := s.db.DeactivateBlock(name); err != nil {
		return res, err
	}
	return res, s.reapply()
}

func (s *Service) checkLocked(name string) (*db.BlockDetail, error) {
	detail, err := s.db.GetBlock(name)
	if err != nil {
		return nil, err
	}
	if !detail.Active {
		return nil, newErr(model.ErrNotActive, "bloco '%s' não está ativo", name)
	}
	if !detail.Locked {
		return nil, newErr(model.ErrNotLocked,
			"bloco '%s' não está travado. Use 'open-turkey stop' para desativar", name)
	}
	return detail, nil
}

// ============================================================================
// Fiscalização (daemon)
// ============================================================================

// Enforce é chamado pelo daemon a cada ciclo: processa timers e agendamentos
// e depois garante que cada camada de bloqueio esteja aplicada.
// Retorna mensagens descrevendo as mudanças automáticas feitas (para log).
func (s *Service) Enforce() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	events, err := s.tick(s.now())
	if err != nil {
		return events, err
	}

	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return events, err
	}
	if len(active) == 0 {
		// Estado limpo: garante que nenhuma regra órfã fique pendurada.
		return events, s.enf.Clear()
	}

	var domains, apps []string
	for _, b := range active {
		domains = append(domains, b.Sites...)
		apps = append(apps, b.Apps...)
	}
	return events, s.enf.Ensure(domains, apps)
}

// Reapply recria (ou remove) todas as camadas a partir do banco.
func (s *Service) Reapply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reapply()
}

// ============================================================================
// Auxiliares (chamar com s.mu travado)
// ============================================================================

// reapply é a antiga reaplicarOuRemoverCamadas: se ainda há blocos ativos,
// reaplica tudo com os domínios/apps restantes; senão, remove as camadas.
func (s *Service) reapply() error {
	domains, err := s.db.GetAllBlockedDomains()
	if err != nil {
		return err
	}
	apps, err := s.db.GetAllBlockedApps()
	if err != nil {
		return err
	}
	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return s.enf.Clear()
	}
	return s.enf.Apply(domains, apps)
}

func (s *Service) reapplyIfActive(name string) error {
	active, err := s.db.IsBlockActive(name)
	if err != nil || !active {
		return err
	}
	return s.reapply()
}

// afterRemoval: se o bloco está ativo e ficou vazio, desativamos (evita um
// "ativo sem nada"); em seguida reaplicamos as camadas.
func (s *Service) afterRemoval(name string) error {
	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if !detail.Active {
		return nil
	}
	if len(detail.Sites) == 0 && len(detail.Apps) == 0 {
		if err := s.db.DeactivateBlock(name); err != nil {
			return err
		}
	}
	return s.reapply()
}

func normalizeDomains(in []string) []string {
	out := make([]string, 0, len(in))
	for _, d := range in {
		if n := blocker.NormalizarDominio(d); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func trimNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

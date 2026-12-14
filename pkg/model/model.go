// Package model define os tipos compartilhados entre o núcleo (internal/core),
// a API do daemon (internal/api), o cliente público (pkg/client) e a GUI.
//
// Fica em pkg/ (e não em internal/) porque a GUI é um módulo Go separado
// (precisa de CGo por causa do Wails) e módulos externos não podem importar
// pacotes internal/. Este pacote não tem dependências além da stdlib.
package model

import "time"

// BlockSummary é a visão resumida de um bloco (usada em listagens e status).
type BlockSummary struct {
	Name      string     `json:"name"`
	SiteCount int        `json:"siteCount"`
	AppCount  int        `json:"appCount"`
	Active    bool       `json:"active"`
	Locked    bool       `json:"locked"`
	LockChars int        `json:"lockChars"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt string     `json:"createdAt"`
}

// Block traz todos os detalhes de um bloco, incluindo as listas completas.
type Block struct {
	BlockSummary
	Sites []string `json:"sites"`
	Apps  []string `json:"apps"`
}

// Status é o retrato atual de todos os blocos.
type Status struct {
	Blocks []BlockSummary `json:"blocks"`
	Now    time.Time      `json:"now"`
}

// Schedule é uma janela recorrente em que um bloco é ativado automaticamente.
//
// Days é uma máscara de bits: bit 0 = segunda, bit 1 = terça, ..., bit 6 = domingo.
// StartMin e EndMin são minutos desde a meia-noite (horário local). Se EndMin
// for menor ou igual a StartMin, a janela atravessa a meia-noite e termina no
// dia seguinte (ex.: 22:00 → 06:00).
type Schedule struct {
	ID        int64  `json:"id"`
	Block     string `json:"block"`
	Days      int    `json:"days"`
	StartMin  int    `json:"startMin"`
	EndMin    int    `json:"endMin"`
	Locked    bool   `json:"locked"`
	LockChars int    `json:"lockChars"`
}

// Máscaras de dias da semana para Schedule.Days.
const (
	Monday = 1 << iota
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
	Sunday

	Weekdays = Monday | Tuesday | Wednesday | Thursday | Friday
	Weekend  = Saturday | Sunday
	AllDays  = Weekdays | Weekend
)

// StartRequest são as opções de ativação de um bloco.
// DurationSec = 0 significa "até ser desativado manualmente".
type StartRequest struct {
	Lock        bool `json:"lock"`
	LockChars   int  `json:"lockChars"`
	DurationSec int  `json:"durationSec"`
}

// ListRequest carrega uma lista de domínios ou processos.
type ListRequest struct {
	Items []string `json:"items"`
}

// CreateBlockRequest cria um bloco novo.
type CreateBlockRequest struct {
	Name string `json:"name"`
}

// Challenge é um desafio de digitação emitido pelo daemon para destravar um bloco.
type Challenge struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Length    int       `json:"length"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// UnlockRequest envia o texto digitado para o desafio identificado por ID.
type UnlockRequest struct {
	ID    string `json:"id"`
	Input string `json:"input"`
}

// UnlockResult descreve o resultado da verificação do desafio.
// Position é 1-based e só é preenchido quando há um caractere divergente.
type UnlockResult struct {
	OK          bool   `json:"ok"`
	Position    int    `json:"position,omitempty"`
	Expected    string `json:"expected,omitempty"`
	Got         string `json:"got,omitempty"`
	TypedLen    int    `json:"typedLen"`
	RequiredLen int    `json:"requiredLen"`
}

// ErrorCode classifica erros da API para que clientes (como a GUI) possam
// mostrar mensagens próprias sem depender do texto (que está em português).
type ErrorCode string

const (
	ErrNotFound        ErrorCode = "not_found"
	ErrAlreadyExists   ErrorCode = "already_exists"
	ErrAlreadyActive   ErrorCode = "already_active"
	ErrNotActive       ErrorCode = "not_active"
	ErrLocked          ErrorCode = "locked"
	ErrNotLocked       ErrorCode = "not_locked"
	ErrEmptyBlock      ErrorCode = "empty_block"
	ErrBlockActive     ErrorCode = "block_active"
	ErrInvalid         ErrorCode = "invalid"
	ErrUnsafeAppName   ErrorCode = "unsafe_app_name"
	ErrChallengeFailed ErrorCode = "challenge_failed"
	ErrInternal        ErrorCode = "internal"
)

// APIError é o corpo JSON de uma resposta de erro.
type APIError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

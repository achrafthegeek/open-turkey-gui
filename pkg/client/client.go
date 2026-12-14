// Package client é o cliente Go da API do daemon do Open Turkey.
//
// O daemon (root) escuta HTTP/JSON num socket Unix. Este pacote é público
// (pkg/) e não usa CGo para poder ser importado pela GUI, que é um módulo Go
// separado.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/brunodcdo/open-turkey/pkg/model"
)

// DefaultSocket é onde o daemon escuta (criado pelo systemd via RuntimeDirectory).
const DefaultSocket = "/run/open-turkey/api.sock"

// SocketEnv permite sobrescrever o caminho do socket (útil em testes/desenvolvimento).
const SocketEnv = "OPEN_TURKEY_SOCKET"

// SocketPath devolve o caminho do socket, respeitando $OPEN_TURKEY_SOCKET.
func SocketPath() string {
	if p := os.Getenv(SocketEnv); p != "" {
		return p
	}
	return DefaultSocket
}

// Error é um erro devolvido pela API.
type Error struct {
	Status  int
	Code    model.ErrorCode
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrUnavailable indica que o daemon não está acessível (socket ausente,
// conexão recusada, etc.).
var ErrUnavailable = errors.New("o serviço open-turkey não está acessível")

// CodeOf extrai o código de erro da API (ou "" se não for um erro da API).
func CodeOf(err error) model.ErrorCode {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Client fala com o daemon pelo socket Unix.
type Client struct {
	http *http.Client
	base string
}

// New cria um cliente. socketPath vazio = SocketPath().
func New(socketPath string) *Client {
	if socketPath == "" {
		socketPath = SocketPath()
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:    2,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{http: &http.Client{Transport: tr, Timeout: 30 * time.Second}, base: "http://open-turkey"}
}

// NewWithHTTP cria um cliente sobre um http.Client e URL base arbitrários (testes).
func NewWithHTTP(hc *http.Client, baseURL string) *Client {
	return &Client{http: hc, base: baseURL}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var ae model.APIError
		if err := json.NewDecoder(resp.Body).Decode(&ae); err != nil || ae.Message == "" {
			ae = model.APIError{Code: model.ErrInternal, Message: resp.Status}
		}
		return &Error{Status: resp.StatusCode, Code: ae.Code, Message: ae.Message}
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func blockPath(name string, suffix string) string {
	return "/v1/blocks/" + url.PathEscape(name) + suffix
}

// Status devolve o estado de todos os blocos.
func (c *Client) Status(ctx context.Context) (model.Status, error) {
	var st model.Status
	err := c.do(ctx, http.MethodGet, "/v1/status", nil, &st)
	return st, err
}

// GetBlock devolve os detalhes de um bloco.
func (c *Client) GetBlock(ctx context.Context, name string) (model.Block, error) {
	var b model.Block
	err := c.do(ctx, http.MethodGet, blockPath(name, ""), nil, &b)
	return b, err
}

// CreateBlock cria um bloco vazio.
func (c *Client) CreateBlock(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/v1/blocks", model.CreateBlockRequest{Name: name}, nil)
}

// RemoveBlock apaga um bloco inativo.
func (c *Client) RemoveBlock(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, ""), nil, nil)
}

// AddSites adiciona domínios a um bloco.
func (c *Client) AddSites(ctx context.Context, name string, domains []string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/sites"), model.ListRequest{Items: domains}, nil)
}

// RemoveSites remove domínios de um bloco.
func (c *Client) RemoveSites(ctx context.Context, name string, domains []string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, "/sites"), model.ListRequest{Items: domains}, nil)
}

// AddApps adiciona processos a um bloco.
func (c *Client) AddApps(ctx context.Context, name string, apps []string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/apps"), model.ListRequest{Items: apps}, nil)
}

// RemoveApps remove processos de um bloco.
func (c *Client) RemoveApps(ctx context.Context, name string, apps []string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, "/apps"), model.ListRequest{Items: apps}, nil)
}

// Start ativa um bloco.
func (c *Client) Start(ctx context.Context, name string, opts model.StartRequest) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/start"), opts, nil)
}

// Stop desativa um bloco não travado.
func (c *Client) Stop(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/stop"), nil, nil)
}

// NewChallenge pede ao daemon um desafio de digitação para destravar o bloco.
func (c *Client) NewChallenge(ctx context.Context, name string) (model.Challenge, error) {
	var ch model.Challenge
	err := c.do(ctx, http.MethodPost, blockPath(name, "/unlock/challenge"), nil, &ch)
	return ch, err
}

// Unlock envia o texto digitado. O desafio é de uso único: após qualquer
// tentativa (certa ou errada) é preciso pedir outro.
func (c *Client) Unlock(ctx context.Context, name, challengeID, input string) (model.UnlockResult, error) {
	var res model.UnlockResult
	err := c.do(ctx, http.MethodPost, blockPath(name, "/unlock"),
		model.UnlockRequest{ID: challengeID, Input: input}, &res)
	return res, err
}

// Schedules lista os agendamentos.
func (c *Client) Schedules(ctx context.Context) ([]model.Schedule, error) {
	var out []model.Schedule
	err := c.do(ctx, http.MethodGet, "/v1/schedules", nil, &out)
	return out, err
}

// CreateSchedule cria um agendamento e devolve-o com o ID preenchido.
func (c *Client) CreateSchedule(ctx context.Context, s model.Schedule) (model.Schedule, error) {
	var out model.Schedule
	err := c.do(ctx, http.MethodPost, "/v1/schedules", s, &out)
	return out, err
}

// DeleteSchedule remove um agendamento.
func (c *Client) DeleteSchedule(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/v1/schedules/"+strconv.FormatInt(id, 10), nil, nil)
}

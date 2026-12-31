// Package client is the Go client for the Open Turkey daemon API.
//
// The daemon (running as root) serves HTTP/JSON on a Unix socket. This package
// is public (pkg/) and CGo-free so it can be imported by the GUI, which is a
// separate Go module.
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

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// DefaultSocket is where the daemon listens (created by systemd via RuntimeDirectory).
const DefaultSocket = "/run/open-turkey/api.sock"

// SocketEnv overrides the socket path (useful for tests/development).
const SocketEnv = "OPEN_TURKEY_SOCKET"

// SocketPath returns the socket path, honoring $OPEN_TURKEY_SOCKET.
func SocketPath() string {
	if p := os.Getenv(SocketEnv); p != "" {
		return p
	}
	return DefaultSocket
}

// Error is an error returned by the API.
type Error struct {
	Status  int
	Code    model.ErrorCode
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrUnavailable means the daemon is unreachable (missing socket, connection
// refused, etc.).
var ErrUnavailable = errors.New("the open-turkey service is unreachable")

// CodeOf extracts the API error code (or "" if err is not an API error).
func CodeOf(err error) model.ErrorCode {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Client talks to the daemon over the Unix socket.
type Client struct {
	http *http.Client
	base string
}

// New creates a client. An empty socketPath means SocketPath().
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

// NewWithHTTP creates a client over an arbitrary http.Client and base URL (tests).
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

// Status returns the state of all blocks.
func (c *Client) Status(ctx context.Context) (model.Status, error) {
	var st model.Status
	err := c.do(ctx, http.MethodGet, "/v1/status", nil, &st)
	return st, err
}

// GetBlock returns a block's details.
func (c *Client) GetBlock(ctx context.Context, name string) (model.Block, error) {
	var b model.Block
	err := c.do(ctx, http.MethodGet, blockPath(name, ""), nil, &b)
	return b, err
}

// CreateBlock creates an empty block.
func (c *Client) CreateBlock(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/v1/blocks", model.CreateBlockRequest{Name: name}, nil)
}

// RemoveBlock deletes an inactive block.
func (c *Client) RemoveBlock(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, ""), nil, nil)
}

// AddSites adds domains to a block.
func (c *Client) AddSites(ctx context.Context, name string, domains []string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/sites"), model.ListRequest{Items: domains}, nil)
}

// RemoveSites removes domains from a block.
func (c *Client) RemoveSites(ctx context.Context, name string, domains []string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, "/sites"), model.ListRequest{Items: domains}, nil)
}

// AddApps adds process names to a block.
func (c *Client) AddApps(ctx context.Context, name string, apps []string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/apps"), model.ListRequest{Items: apps}, nil)
}

// RemoveApps removes process names from a block.
func (c *Client) RemoveApps(ctx context.Context, name string, apps []string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, "/apps"), model.ListRequest{Items: apps}, nil)
}

// AddYouTube adds YouTube rules (model.YouTubeRules) to a block.
func (c *Client) AddYouTube(ctx context.Context, name string, rules []string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/youtube"), model.ListRequest{Items: rules}, nil)
}

// RemoveYouTube removes YouTube rules from a block (refused while locked).
func (c *Client) RemoveYouTube(ctx context.Context, name string, rules []string) error {
	return c.do(ctx, http.MethodDelete, blockPath(name, "/youtube"), model.ListRequest{Items: rules}, nil)
}

// AddRedirectURLs adds places to go to when a blocked website is opened.
func (c *Client) AddRedirectURLs(ctx context.Context, urls []string) error {
	return c.do(ctx, http.MethodPost, "/v1/redirect/urls", model.ListRequest{Items: urls}, nil)
}

// RemoveRedirectURLs removes URLs from the redirect list.
func (c *Client) RemoveRedirectURLs(ctx context.Context, urls []string) error {
	return c.do(ctx, http.MethodDelete, "/v1/redirect/urls", model.ListRequest{Items: urls}, nil)
}

// SetRedirectRandom picks a random URL each time instead of going in order.
func (c *Client) SetRedirectRandom(ctx context.Context, random bool) error {
	return c.do(ctx, http.MethodPut, "/v1/redirect/random", model.RedirectRandomRequest{Random: random}, nil)
}

// Start activates a block.
func (c *Client) Start(ctx context.Context, name string, opts model.StartRequest) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/start"), opts, nil)
}

// Stop deactivates an unlocked block.
func (c *Client) Stop(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, blockPath(name, "/stop"), nil, nil)
}

// NewChallenge asks the daemon for a typing challenge to unlock the block.
func (c *Client) NewChallenge(ctx context.Context, name string) (model.Challenge, error) {
	var ch model.Challenge
	err := c.do(ctx, http.MethodPost, blockPath(name, "/unlock/challenge"), nil, &ch)
	return ch, err
}

// Unlock submits the typed text. Challenges are single-use: after any attempt
// (right or wrong) a new one must be requested.
func (c *Client) Unlock(ctx context.Context, name, challengeID, input string) (model.UnlockResult, error) {
	var res model.UnlockResult
	err := c.do(ctx, http.MethodPost, blockPath(name, "/unlock"),
		model.UnlockRequest{ID: challengeID, Input: input}, &res)
	return res, err
}

// NewScheduleChallenge asks the daemon for the typing challenge that removes
// a locked schedule.
func (c *Client) NewScheduleChallenge(ctx context.Context, id int64) (model.Challenge, error) {
	var ch model.Challenge
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/v1/schedules/%d/unlock/challenge", id), nil, &ch)
	return ch, err
}

// UnlockSchedule submits the typed text; on success the schedule is removed.
func (c *Client) UnlockSchedule(ctx context.Context, id int64, challengeID, input string) (model.UnlockResult, error) {
	var res model.UnlockResult
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/v1/schedules/%d/unlock", id),
		model.UnlockRequest{ID: challengeID, Input: input}, &res)
	return res, err
}

// Schedules lists the schedules.
func (c *Client) Schedules(ctx context.Context) ([]model.Schedule, error) {
	var out []model.Schedule
	err := c.do(ctx, http.MethodGet, "/v1/schedules", nil, &out)
	return out, err
}

// CreateSchedule creates a schedule and returns it with its ID set.
func (c *Client) CreateSchedule(ctx context.Context, s model.Schedule) (model.Schedule, error) {
	var out model.Schedule
	err := c.do(ctx, http.MethodPost, "/v1/schedules", s, &out)
	return out, err
}

// DeleteSchedule removes a schedule.
func (c *Client) DeleteSchedule(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/v1/schedules/"+strconv.FormatInt(id, 10), nil, nil)
}

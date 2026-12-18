package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultBaseURL = "https://app.verticalai.com.au"

type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

type StaticToken string

func (t StaticToken) Token(context.Context) (string, error) { return string(t), nil }

type Client struct {
	BaseURL    string
	Tokens     TokenSource
	HTTP       *http.Client
	UserAgent  string
	MaxRetries int
	Sleep      func(context.Context, time.Duration) error
}

type Problem struct {
	Status int            `json:"status"`
	Code   string         `json:"code"`
	Title  string         `json:"title"`
	Detail string         `json:"detail"`
	Errors []ProblemField `json:"errors,omitempty"`
	Extra  map[string]any `json:"-"`
	Header http.Header    `json:"-"`
}

type ProblemField struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (p *Problem) Error() string {
	detail := p.Detail
	if detail == "" {
		detail = p.Title
	}
	if len(p.Errors) > 0 {
		parts := make([]string, 0, len(p.Errors))
		for _, e := range p.Errors {
			parts = append(parts, fmt.Sprintf("%s: %s", e.Path, e.Message))
		}
		detail = fmt.Sprintf("%s (%s)", detail, strings.Join(parts, "; "))
	}
	return fmt.Sprintf("Vertical AI API %d %s: %s", p.Status, p.Code, detail)
}

func IsNotFound(err error) bool {
	var p *Problem
	return errors.As(err, &p) && p.Status == http.StatusNotFound
}

func HasCode(err error, code string) bool {
	var p *Problem
	return errors.As(err, &p) && p.Code == code
}

func New(baseURL string, tokens TokenSource, userAgent string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Tokens:     tokens,
		HTTP:       &http.Client{Timeout: 120 * time.Second},
		UserAgent:  userAgent,
		MaxRetries: 4,
		Sleep:      sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func newIdempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tf-" + hex.EncodeToString(b)
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout ||
		status == http.StatusConflict
}

func backoff(attempt int, h http.Header) time.Duration {
	if h != nil {
		if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s >= 0 && s <= 120 {
			return time.Duration(s) * time.Second
		}
	}
	d := time.Duration(1<<attempt) * 500 * time.Millisecond
	if d > 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	key := ""
	if method == http.MethodPost {
		key = newIdempotencyKey()
	}
	u := c.BaseURL + "/api/v1" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var last error
	for attempt := 0; ; attempt++ {
		status, header, raw, err := c.once(ctx, method, u, payload, key)
		if err == nil && status >= 200 && status < 300 {
			if out == nil || len(bytes.TrimSpace(raw)) == 0 {
				return nil
			}
			return json.Unmarshal(raw, out)
		}
		var wait time.Duration
		if err != nil {
			last = err
			wait = backoff(attempt, nil)
		} else {
			last = parseProblem(status, header, raw)
			if !retryable(status) || (status == http.StatusConflict && !HasCode(last, "idempotency_key_in_use")) {
				return last
			}
			wait = backoff(attempt, header)
		}
		if attempt >= c.MaxRetries {
			return last
		}
		if err := c.Sleep(ctx, wait); err != nil {
			return last
		}
	}
}

func (c *Client) once(ctx context.Context, method, u string, payload []byte, key string) (int, http.Header, []byte, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	token, err := c.Tokens.Token(ctx)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("getting a Vertical AI token: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return 0, nil, nil, err
	}
	return res.StatusCode, res.Header, raw, nil
}

func parseProblem(status int, header http.Header, raw []byte) error {
	p := &Problem{Status: status, Header: header}
	if err := json.Unmarshal(raw, p); err != nil || (p.Code == "" && p.Detail == "") {
		text := strings.TrimSpace(string(raw))
		if len(text) > 500 {
			text = text[:500]
		}
		p.Code = "http_" + strconv.Itoa(status)
		p.Detail = text
	}
	_ = json.Unmarshal(raw, &p.Extra)
	if p.Status == 0 {
		p.Status = status
	}
	return p
}

type GitHubActionsToken struct {
	Audience   string
	RequestURL string
	Bearer     string
	HTTP       *http.Client
	Now        func() time.Time

	mu      sync.Mutex
	cached  string
	expires time.Time
}

func (g *GitHubActionsToken) Token(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	if g.cached != "" && now().Before(g.expires) {
		return g.cached, nil
	}
	if g.RequestURL == "" || g.Bearer == "" {
		return "", errors.New("this job has no GitHub Actions OIDC token: give it `permissions: id-token: write`")
	}
	u, err := url.Parse(g.RequestURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("audience", g.Audience)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+g.Bearer)
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub refused the OIDC token request with %d", res.StatusCode)
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", err
	}
	if body.Value == "" {
		return "", errors.New("GitHub returned an empty OIDC token")
	}
	g.cached = body.Value
	g.expires = now().Add(4 * time.Minute)
	return g.cached, nil
}

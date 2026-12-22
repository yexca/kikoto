// Package openlist reads an OpenList server through its HTTP API: it signs in,
// lists directories, and builds the download address of a file. It never
// writes to the server.
//
// Every API call goes to the configured origin and follows no redirect, so the
// stored password and the session token never leave that origin. Download
// addresses are built here but fetched by the caller's source transport, which
// applies the source's outbound host rules to every redirect hop.
package openlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/yexca/kikoto/backend/internal/buildinfo"
)

const (
	maxJSONBytes int64 = 8 << 20
	// listPageSize bounds one directory page.
	listPageSize = 200
	// maxListPages bounds the pages read from one directory.
	maxListPages = 500
)

// ErrRedirect reports that an API call answered with a redirect, which the
// client never follows.
var ErrRedirect = errors.New("openlist API answered with a redirect")

// ErrResponseTooLarge reports an API response above the client's bound.
var ErrResponseTooLarge = errors.New("openlist API response is too large")

// StatusError reports a non-2xx HTTP response without its body.
type StatusError struct{ Code int }

func (err StatusError) Error() string { return fmt.Sprintf("openlist returned HTTP %d", err.Code) }

// APIError is an answer whose envelope code is not 200. Message is the
// server's text: it may name paths, so it belongs in protected logs only and
// is not part of Error.
type APIError struct {
	Code    int
	Message string
}

func (err *APIError) Error() string { return fmt.Sprintf("openlist answered code %d", err.Code) }

// IsUnauthorized reports an answer that rejects the session or credentials.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusUnauthorized
	}
	var statusErr StatusError
	return errors.As(err, &statusErr) && statusErr.Code == http.StatusUnauthorized
}

// IsNotFound reports an answer that says the path does not exist. OpenList
// answers a missing path with code 500 and its storage driver's message: the
// local driver's names the object not found, and a driver that asks another
// HTTP server, such as WebDAV, ends with that server's 404 status.
func IsNotFound(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		message := strings.ToLower(strings.TrimSpace(apiErr.Message))
		return apiErr.Code == http.StatusNotFound || strings.Contains(message, "not found") || strings.HasSuffix(message, ": 404")
	}
	var statusErr StatusError
	return errors.As(err, &statusErr) && statusErr.Code == http.StatusNotFound
}

// IsTransient reports a failure that a later request may not get: HTTP 429 or
// 5xx, code 429, or an origin that asked to retry later.
//
// Code 500 is not one of them. OpenList answers every failure behind a path
// with it, a missing path and a storage that is switched off or refuses its
// credentials as much as a storage that is briefly down, and only the
// storage driver's own wording tells them apart. A refused sign-in is not one
// either, whatever its code: OpenList answers 429 after repeated wrong
// passwords, and another attempt prolongs that block.
func IsTransient(err error) bool {
	var signIn *SignInError
	if errors.As(err, &signIn) && signInRefused(signIn.Err) {
		return false
	}
	if errors.Is(err, ErrRateLimited) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusTooManyRequests {
		return true
	}
	var statusErr StatusError
	return errors.As(err, &statusErr) && (statusErr.Code == http.StatusTooManyRequests || statusErr.Code >= 500)
}

func isForbidden(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusForbidden
	}
	var statusErr StatusError
	return errors.As(err, &statusErr) && statusErr.Code == http.StatusForbidden
}

// Credentials sign a client in. An empty username uses guest access.
type Credentials struct {
	Username string
	Password string
}

// Entry is one object in a directory listing.
type Entry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	IsDir    bool   `json:"is_dir"`
	Modified string `json:"modified"`
	Sign     string `json:"sign"`
}

// TokenStore keeps session tokens across clients, which are built per request.
// A token is kept under a key that names the source and its credentials, so a
// changed password never reuses an old session.
type TokenStore struct {
	mu     sync.Mutex
	tokens map[string]string
	// bases keeps the base path the server reported for each key.
	bases map[string]string
}

// NewTokenStore returns an empty store.
func NewTokenStore() *TokenStore {
	return &TokenStore{tokens: map[string]string{}, bases: map[string]string{}}
}

func (store *TokenStore) basePath(key string) (string, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	base, ok := store.bases[key]
	return base, ok
}

func (store *TokenStore) setBasePath(key, base string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.bases[key] = base
}

func (store *TokenStore) get(key string) string {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.tokens[key]
}

func (store *TokenStore) set(key, token string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.tokens[key] = token
}

// forget drops the token only if it is still the one that failed, so a
// concurrent fresh sign-in is kept.
func (store *TokenStore) forget(key, token string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.tokens[key] == token {
		delete(store.tokens, key)
	}
}

// ForgetPrefix drops every token and base path whose key starts with prefix.
func (store *TokenStore) ForgetPrefix(prefix string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for key := range store.tokens {
		if strings.HasPrefix(key, prefix) {
			delete(store.tokens, key)
		}
	}
	for key := range store.bases {
		if strings.HasPrefix(key, prefix) {
			delete(store.bases, key)
		}
	}
}

// Client reads one OpenList server.
type Client struct {
	base     *url.URL
	http     *http.Client
	creds    Credentials
	tokens   *TokenStore
	tokenKey string
}

// NewClient returns a client for the server at baseURL. tokenKey names the
// source in tokens; a nil store keeps tokens for this client only.
func NewClient(baseURL string, httpClient *http.Client, creds Credentials, tokens *TokenStore, tokenKey string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("openlist address must be an HTTP(S) URL without credentials")
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	if httpClient == nil {
		return nil, fmt.Errorf("openlist client needs an HTTP client")
	}
	// API calls never follow a redirect: the credentials and token stay on
	// the configured origin.
	apiClient := *httpClient
	apiClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if tokens == nil {
		tokens = NewTokenStore()
	}
	creds.Username = strings.TrimSpace(creds.Username)
	return &Client{base: parsed, http: &apiClient, creds: creds, tokens: tokens, tokenKey: tokenKey}, nil
}

// Health lists the root directory's first entry.
func (c *Client) Health(ctx context.Context, root string) error {
	_, _, err := c.listPage(ctx, root, 1, 1, false)
	return err
}

// List returns every entry of a directory, reading it page by page. The
// server may answer from its own cache of the storage behind it.
func (c *Client) List(ctx context.Context, dir string) ([]Entry, error) {
	return c.list(ctx, dir, false)
}

// ListRefreshed lists a directory after asking the server to read it from its
// storage again instead of from its cache. A server answers that request only
// for an account that may write to the folder; one that refuses it is listed
// from its cache, and refreshed reports which one happened.
func (c *Client) ListRefreshed(ctx context.Context, dir string) (entries []Entry, refreshed bool, err error) {
	entries, err = c.list(ctx, dir, true)
	if err == nil {
		return entries, true, nil
	}
	// The server answers a refused refresh, like a folder the account may
	// not read, with code 403. A plain listing tells the two apart.
	if !isForbidden(err) {
		return nil, false, err
	}
	entries, err = c.list(ctx, dir, false)
	return entries, false, err
}

// ErrListingChanged reports a directory whose pages disagree: the folder
// changed while it was read, so an entry may have moved between pages and
// been skipped. Such a listing says nothing about what the folder lacks.
var ErrListingChanged = errors.New("openlist directory changed while it was listed")

// list reads every page of a directory. A storage the server does not cache
// is read again for every page, so a change between pages shifts the entries
// of later ones; a listing whose pages disagree is read once more, without a
// refresh, and fails if they disagree again.
func (c *Client) list(ctx context.Context, dir string, refresh bool) ([]Entry, error) {
	entries, err := c.listPages(ctx, dir, refresh)
	if errors.Is(err, ErrListingChanged) {
		entries, err = c.listPages(ctx, dir, false)
	}
	return entries, err
}

// listPages reads a directory page by page. Every page reports the
// directory's total, which must stay the same and match what the pages hold.
func (c *Client) listPages(ctx context.Context, dir string, refresh bool) ([]Entry, error) {
	entries := []Entry{}
	total := 0
	for page := 1; page <= maxListPages; page++ {
		// Only the first page asks for a refresh: the server reads the
		// whole directory then and serves later pages from it.
		content, pageTotal, err := c.listPage(ctx, dir, page, listPageSize, refresh && page == 1)
		if err != nil {
			return nil, err
		}
		if page == 1 {
			total = pageTotal
		} else if pageTotal != total {
			return nil, ErrListingChanged
		}
		entries = append(entries, content...)
		if len(content) < listPageSize || (total > 0 && len(entries) >= total) {
			// A server that reports no total is trusted to end with a short
			// page.
			if total > 0 && len(entries) != total {
				return nil, ErrListingChanged
			}
			return entries, nil
		}
	}
	return nil, fmt.Errorf("openlist directory has more than %d entries: %w", maxListPages*listPageSize, ErrTooLarge)
}

type listRequest struct {
	Path     string `json:"path"`
	Password string `json:"password"`
	Page     int    `json:"page"`
	PerPage  int    `json:"per_page"`
	Refresh  bool   `json:"refresh"`
}

type listData struct {
	Content []Entry `json:"content"`
	Total   int     `json:"total"`
}

func (c *Client) listPage(ctx context.Context, dir string, page, perPage int, refresh bool) ([]Entry, int, error) {
	var data listData
	if err := c.call(ctx, http.MethodPost, "/api/fs/list", listRequest{Path: CleanPath(dir), Page: page, PerPage: perPage, Refresh: refresh}, &data); err != nil {
		return nil, 0, err
	}
	if data.Content == nil {
		data.Content = []Entry{}
	}
	return data.Content, data.Total, nil
}

type meData struct {
	BasePath string `json:"base_path"`
}

// BasePath is the folder the signed-in user, or the guest, is confined to.
// Listing paths are relative to it, while download addresses and their signs
// use the full server path. It is read once per sign-in.
func (c *Client) BasePath(ctx context.Context) (string, error) {
	if base, ok := c.tokens.basePath(c.tokenKey); ok {
		return base, nil
	}
	var data meData
	if err := c.call(ctx, http.MethodGet, "/api/me", nil, &data); err != nil {
		return "", fmt.Errorf("read openlist user: %w", err)
	}
	base := CleanPath(data.BasePath)
	c.tokens.setBasePath(c.tokenKey, base)
	return base, nil
}

// ServerPath is the full server path of a listing path below base.
func ServerPath(base, listingPath string) string {
	return JoinPath(base, CleanPath(listingPath))
}

// DownloadURL is the server's download address of the file at filePath, a
// full server path (see ServerPath). The sign the listing returned
// authorizes it without a session token.
func (c *Client) DownloadURL(filePath, sign string) string {
	target := *c.base
	target.Path = c.base.Path + "/d" + CleanPath(filePath)
	target.RawPath = c.base.EscapedPath() + "/d" + EscapePath(CleanPath(filePath))
	if sign = strings.TrimSpace(sign); sign != "" {
		target.RawQuery = url.Values{"sign": {sign}}.Encode()
	}
	return target.String()
}

// CleanRootPath returns the clean server path of a root folder an
// administrator typed: surrounding spaces are dropped and backslashes read as
// slashes. "/" for an empty value.
func CleanRootPath(value string) string {
	return CleanPath(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"))
}

// CleanPath returns an absolute, clean server path: "/" for an empty value.
// A name keeps its spaces, as the server gives it: a folder named "Foo " is
// another folder than "Foo".
func CleanPath(value string) string {
	return path.Clean("/" + value)
}

// JoinPath joins a directory and an entry name.
func JoinPath(dir, name string) string {
	return CleanPath(strings.TrimRight(CleanPath(dir), "/") + "/" + name)
}

// EscapePath escapes each segment of a server path.
func EscapePath(value string) string {
	segments := strings.Split(value, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

// userAgent is the User-Agent of every OpenList API request.
func userAgent() string {
	return buildinfo.UserAgent() + " OpenList client"
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginData struct {
	Token string `json:"token"`
}

// call runs one API request with the session token. A rejected token signs in
// again once.
func (c *Client) call(ctx context.Context, method, apiPath string, payload any, data any) error {
	for attempt := 0; ; attempt++ {
		token, err := c.token(ctx)
		if err != nil {
			return err
		}
		err = c.send(ctx, method, apiPath, token, payload, data)
		if err != nil && attempt == 0 && token != "" && IsUnauthorized(err) {
			c.tokens.forget(c.tokenKey, token)
			continue
		}
		return err
	}
}

func (c *Client) token(ctx context.Context) (string, error) {
	if c.creds.Username == "" {
		return "", nil
	}
	if token := c.tokens.get(c.tokenKey); token != "" {
		return token, nil
	}
	var data loginData
	if err := c.send(ctx, http.MethodPost, "/api/auth/login", "", loginRequest{Username: c.creds.Username, Password: c.creds.Password}, &data); err != nil {
		return "", &SignInError{Err: err}
	}
	token := strings.TrimSpace(data.Token)
	if token == "" {
		return "", &SignInError{Err: &APIError{Code: http.StatusUnauthorized, Message: "the server returned no token"}}
	}
	c.tokens.set(c.tokenKey, token)
	return token, nil
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) send(ctx context.Context, method, apiPath string, token string, payload any, data any) error {
	var body io.Reader = http.NoBody
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	target := *c.base
	target.Path = c.base.Path + apiPath
	target.RawPath = ""
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")
	// A server behind a bot filter, such as a CDN in front of it, refuses
	// Go's default User-Agent with HTTP 403, so the client names itself like
	// every other Kikoto source client does.
	request.Header.Set("User-Agent", userAgent())
	if token != "" {
		request.Header.Set("Authorization", token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return ErrRedirect
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return StatusError{Code: response.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxJSONBytes+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxJSONBytes {
		return ErrResponseTooLarge
	}
	var answer envelope
	if err := json.Unmarshal(raw, &answer); err != nil {
		return fmt.Errorf("decode openlist answer: %w", err)
	}
	if answer.Code != http.StatusOK {
		return &APIError{Code: answer.Code, Message: answer.Message}
	}
	if data == nil || len(answer.Data) == 0 || string(answer.Data) == "null" {
		return nil
	}
	if err := json.Unmarshal(answer.Data, data); err != nil {
		return fmt.Errorf("decode openlist data: %w", err)
	}
	return nil
}

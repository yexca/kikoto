// Package dltree reads a DLTree index server and keeps a local mirror of the
// work codes it lists. A DLTree source only answers whether it lists a code:
// it has no files, no download links, and no catalog, and Kikoto never asks
// it for any.
//
// Every request goes to the configured base URL with the contract's own
// prefix, follows no redirect, and reads a bounded body, so the optional
// token never leaves the configured origin.
package dltree

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// apiPrefix is the contract's path below the base URL.
	apiPrefix = "/work-index/v1"
	// apiName and apiVersion are the contract a server must declare.
	apiName    = "work-index"
	apiVersion = 1

	maxJSONBytes int64 = 8 << 20
	// PageSize is the entries asked for per page.
	PageSize = 1000
	// MaxLookupCodes bounds the codes of one lookup.
	MaxLookupCodes = 200
	// maxTextLength bounds a stored title or circle, in characters.
	maxTextLength = 512
)

// ErrRedirect reports that a request answered with a redirect, which the
// client never follows.
var ErrRedirect = errors.New("dltree answered with a redirect")

// ErrResponseTooLarge reports a response above the client's bound.
var ErrResponseTooLarge = errors.New("dltree response is too large")

// ErrUnsupportedAPI reports a server that does not declare the contract and
// version this client reads.
var ErrUnsupportedAPI = errors.New("dltree server does not offer a supported work index API")

// APIError is a non-2xx answer. Code is the contract's error code when the
// body carried one. The server's message is for its own logs and is not kept.
type APIError struct {
	Status int
	Code   string
}

func (err *APIError) Error() string {
	if err.Code != "" {
		return fmt.Sprintf("dltree returned HTTP %d (%s)", err.Status, err.Code)
	}
	return fmt.Sprintf("dltree returned HTTP %d", err.Status)
}

func errorCode(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

// IsRevisionChanged reports a listing whose revision moved while it was read.
func IsRevisionChanged(err error) bool { return errorCode(err) == "revision_changed" }

// IsSinceExpired reports a change listing the server can no longer answer.
func IsSinceExpired(err error) bool { return errorCode(err) == "since_expired" }

// The optional entry fields a server may declare in its health's fields. A
// server that declares none, such as one older than these fields, sends only
// the fields every server sends.
const (
	FieldVoiceActors    = "voiceActors"
	FieldSaleDate       = "saleDate"
	FieldWorkType       = "workType"
	FieldListedRevision = "listedRevision"
)

// knownFields are the optional fields this client reads, in the order Fields
// lists them.
var knownFields = []string{FieldVoiceActors, FieldSaleDate, FieldWorkType, FieldListedRevision}

// Health is the server's current state. Fields lists the optional entry
// fields the server provides, of those this client reads; an older server
// declares none.
type Health struct {
	Revision   int64      `json:"revision"`
	EntryCount int64      `json:"entryCount"`
	UpdatedAt  *time.Time `json:"updatedAt"`
	ServerName string     `json:"serverName"`
	Fields     []string   `json:"fields"`
}

// Entry is one code a server lists, or a tombstone in a change listing.
// VoiceActors, SaleDate, WorkType, and ListedRevision are the optional fields:
// nil when the server does not send them.
type Entry struct {
	Code            string   `json:"code"`
	Title           *string  `json:"title"`
	Circle          *string  `json:"circle"`
	SizeBytes       *int64   `json:"sizeBytes"`
	ChangedRevision int64    `json:"changedRevision"`
	Deleted         bool     `json:"deleted"`
	VoiceActors     []string `json:"voiceActors"`
	SaleDate        *string  `json:"saleDate"`
	WorkType        *string  `json:"workType"`
	ListedRevision  *int64   `json:"listedRevision"`
}

// maxVoiceActors bounds the voice actors kept for one entry.
const maxVoiceActors = 32

// saleDatePattern is the only sale date form the contract allows.
var saleDatePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// normalizeOptional keeps an entry's optional fields within the contract:
// voice actors are clipped, blank or repeated ones dropped, and bounded; a
// sale date that is not a valid YYYY-MM-DD and a negative listed revision are
// dropped. An entry that sent no voice actors keeps nil.
func (entry *Entry) normalizeOptional() {
	if entry.VoiceActors != nil {
		names := make([]string, 0, min(len(entry.VoiceActors), maxVoiceActors))
		seen := map[string]bool{}
		for _, name := range entry.VoiceActors {
			if name = clip(name); name != "" && !seen[name] && len(names) < maxVoiceActors {
				seen[name] = true
				names = append(names, name)
			}
		}
		entry.VoiceActors = names
	}
	if entry.SaleDate != nil {
		date := strings.TrimSpace(*entry.SaleDate)
		if _, err := time.Parse(time.DateOnly, date); err != nil || !saleDatePattern.MatchString(date) {
			entry.SaleDate = nil
		} else {
			entry.SaleDate = &date
		}
	}
	if entry.WorkType != nil {
		if kind := clip(*entry.WorkType); kind != "" {
			entry.WorkType = &kind
		} else {
			entry.WorkType = nil
		}
	}
	if entry.ListedRevision != nil && *entry.ListedRevision < 0 {
		entry.ListedRevision = nil
	}
}

// declaredFields keeps, in a stable order, the fields of a health answer this
// client reads.
func declaredFields(fields []string) []string {
	declared := map[string]bool{}
	for _, field := range fields {
		declared[strings.TrimSpace(field)] = true
	}
	result := []string{}
	for _, field := range knownFields {
		if declared[field] {
			result = append(result, field)
		}
	}
	return result
}

// Page is one page of a snapshot or change listing.
type Page struct {
	Revision   int64   `json:"revision"`
	Entries    []Entry `json:"entries"`
	NextCursor *string `json:"nextCursor"`
}

// LookupResult answers a lookup: every asked code is in Found or Missing.
type LookupResult struct {
	Revision int64    `json:"revision"`
	Found    []Entry  `json:"found"`
	Missing  []string `json:"missing"`
}

// Client reads one DLTree server.
type Client struct {
	base  *url.URL
	http  *http.Client
	token string
}

// NewClient returns a client for the server at baseURL. An empty token sends
// no Authorization header.
func NewClient(baseURL string, httpClient *http.Client, token string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("dltree address must be an HTTP(S) URL without credentials")
	}
	if httpClient == nil {
		return nil, errors.New("dltree client needs an HTTP client")
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	parsed.Path = withoutAPIPrefix(strings.TrimRight(parsed.Path, "/"))
	parsed.RawPath = ""
	apiClient := *httpClient
	apiClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: parsed, http: &apiClient, token: strings.TrimSpace(token)}, nil
}

// withoutAPIPrefix drops the contract's path from the end of a base path, so
// an address pasted with it still names the server.
func withoutAPIPrefix(path string) string {
	if strings.HasSuffix(strings.ToLower(path), apiPrefix) {
		return strings.TrimRight(path[:len(path)-len(apiPrefix)], "/")
	}
	return path
}

// NormalizeAddress returns a server address without the contract's path at
// its end, or the address unchanged when it has none.
func NormalizeAddress(address string) string {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil {
		return address
	}
	path := strings.TrimRight(parsed.Path, "/")
	if trimmed := withoutAPIPrefix(path); trimmed != path {
		parsed.Path, parsed.RawPath = trimmed, ""
		return parsed.String()
	}
	return address
}

// errUndecodable reports a 2xx answer whose body is not the expected JSON.
var errUndecodable = errors.New("dltree response is not valid JSON")

// Health reads the server's state and refuses a server that does not declare
// the contract this client reads. An address with no health resource, or one
// that answers it with something other than JSON, such as a web page, does
// not serve the contract either.
func (c *Client) Health(ctx context.Context) (Health, error) {
	var body struct {
		API     string `json:"api"`
		Version int    `json:"version"`
		Health
	}
	if err := c.do(ctx, http.MethodGet, "/health", nil, nil, &body); err != nil {
		var apiErr *APIError
		if errors.Is(err, errUndecodable) || (errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound) {
			return Health{}, fmt.Errorf("%w: %w", ErrUnsupportedAPI, err)
		}
		return Health{}, err
	}
	if body.API != apiName || body.Version != apiVersion {
		return Health{}, ErrUnsupportedAPI
	}
	if body.Revision < 0 {
		return Health{}, ErrUnsupportedAPI
	}
	body.ServerName = clip(body.ServerName)
	body.Fields = declaredFields(body.Fields)
	return body.Health, nil
}

// Entries reads one page. A nil since reads the snapshot; otherwise the
// changes after since, tombstones included.
func (c *Client) Entries(ctx context.Context, since *int64, cursor string) (Page, error) {
	query := url.Values{"limit": {strconv.Itoa(PageSize)}}
	if since != nil {
		query.Set("since", strconv.FormatInt(*since, 10))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	var page Page
	if err := c.do(ctx, http.MethodGet, "/entries", query, nil, &page); err != nil {
		return Page{}, err
	}
	for index := range page.Entries {
		page.Entries[index].normalizeOptional()
	}
	return page, nil
}

// Lookup asks for at most MaxLookupCodes codes at once.
func (c *Client) Lookup(ctx context.Context, codes []string) (LookupResult, error) {
	if len(codes) == 0 || len(codes) > MaxLookupCodes {
		return LookupResult{}, fmt.Errorf("dltree lookup takes 1 to %d codes", MaxLookupCodes)
	}
	var result LookupResult
	if err := c.do(ctx, http.MethodPost, "/lookup", nil, map[string][]string{"codes": codes}, &result); err != nil {
		return LookupResult{}, err
	}
	for index := range result.Found {
		result.Found[index].normalizeOptional()
	}
	return result, nil
}

func (c *Client) do(ctx context.Context, method, apiPath string, query url.Values, payload any, target any) error {
	endpoint := *c.base
	endpoint.Path = c.base.Path + apiPrefix + apiPath
	endpoint.RawPath = ""
	endpoint.RawQuery = query.Encode()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return ErrRedirect
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxJSONBytes+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxJSONBytes {
		return ErrResponseTooLarge
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &failure); err != nil {
			// A body outside the contract still reports its status.
			return &APIError{Status: response.StatusCode}
		}
		return &APIError{Status: response.StatusCode, Code: clip(failure.Error.Code)}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: %w", errUndecodable, err)
	}
	return nil
}

// clip trims a display string and bounds its length.
func clip(value string) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= maxTextLength {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxTextLength])
}

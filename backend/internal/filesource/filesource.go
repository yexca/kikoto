// Package filesource reads stored file sources: a file_source row, its
// file_source_endpoint, and the JSON settings they hold. Every reader decodes
// and normalizes a record here, so all of them see the same values. A stored
// setting that cannot be decoded is reported on the record rather than
// replaced with defaults the administrator never chose.
package filesource

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	// TypeKikoeruCompatible is a remote source with a Kikoeru-compatible API.
	TypeKikoeruCompatible = "kikoeru_compatible"
	// TypeKikoeruCompatible178 is a retained remote type that existing sources
	// keep but new configuration cannot select.
	TypeKikoeruCompatible178 = "kikoeru_compatible_number178"
	// TypeOpenList is a remote file server read through the OpenList API. It
	// lists folders below a configured root and has no work catalog.
	TypeOpenList = "openlist"
	// TypeDLTree is an index source read through the DLTree work index API. It
	// only says which work codes its server lists: it has no files, no
	// catalog, and no remote API the remote layer reads.
	TypeDLTree = "dltree"
	// TypeLocalFolder is the local library, managed by the local scan settings.
	TypeLocalFolder = "local_folder"

	// CapabilityMetadata is the capability a remote source declares when it
	// can describe works, not only serve their files.
	CapabilityMetadata = "metadata"
	// DefaultRequestLanguage is the request language of a remote source that
	// stores none.
	DefaultRequestLanguage = "ja-JP"
)

// ErrUnreadableSettings marks a record whose stored JSON settings cannot be
// decoded.
var ErrUnreadableSettings = errors.New("stored file source settings cannot be decoded")

// remoteTypes lists every source type with a remote API.
var remoteTypes = []string{TypeKikoeruCompatible, TypeKikoeruCompatible178, TypeOpenList}

// IsRemoteType reports whether a source type has a remote API.
func IsRemoteType(sourceType string) bool {
	for _, remote := range remoteTypes {
		if sourceType == remote {
			return true
		}
	}
	return false
}

// RemoteTypes returns every source type with a remote API.
func RemoteTypes() []string {
	return append([]string(nil), remoteTypes...)
}

// HasCatalog reports whether a source type's API describes works: it lists,
// sorts, and searches works with their covers, tags, circles, and voice
// actors, ranks popular works, and may offer the metadata capability. A
// source without a catalog only knows the work folders it holds.
func HasCatalog(sourceType string) bool {
	return sourceType == TypeKikoeruCompatible || sourceType == TypeKikoeruCompatible178
}

// Config is the stored file_source.config_json.
type Config struct {
	SaveRootTemplate string `json:"saveRootTemplate,omitempty"`
	ScanDepth        *int   `json:"scanDepth,omitempty"`
	RequestLanguage  string `json:"requestLanguage,omitempty"`
	// Capabilities declares what a remote source offers beyond its files. A
	// nil list keeps the source type's default; an empty list declares none.
	Capabilities *[]string `json:"capabilities,omitempty"`
	// RootPath is the server folder an OpenList source reads below; work
	// folders are searched ScanDepth levels below it.
	RootPath string `json:"rootPath,omitempty"`
	// UserAgent replaces the User-Agent of every request to a remote source,
	// for a server whose front end refuses clients it does not know. Empty
	// keeps each client's own Kikoto User-Agent.
	UserAgent string `json:"userAgent,omitempty"`
	// AutoSync lets a DLTree source's mirror sync on its own: once when the
	// source is added or enabled, then every SyncIntervalHours. Without it the
	// mirror changes only through Sync now.
	AutoSync bool `json:"autoSync,omitempty"`
	// SyncIntervalHours is how often a DLTree source's mirror syncs on its own.
	SyncIntervalHours int `json:"syncIntervalHours,omitempty"`
	// AutoFillCards lets an OpenList source fill, after each index run, the
	// cards of the codes that run found new to its index, and a DLTree source,
	// after each sync, the cards of the codes that sync found newly listed.
	// Without it only an administrator starts a card fill.
	AutoFillCards bool `json:"autoFillCards,omitempty"`
	// AutoFillCovers caches each product cover with an automatic card fill.
	AutoFillCovers bool `json:"autoFillCovers,omitempty"`
}

const (
	// DefaultSyncIntervalHours is a DLTree source's sync interval when it
	// stores none: daily.
	DefaultSyncIntervalHours = 24
	// MaxSyncIntervalHours bounds the configured interval to a week.
	MaxSyncIntervalHours = 168
)

// Credential signs a source in. It is stored apart from the settings and is
// never returned by the API: only whether a password is set is.
type Credential struct {
	Username string
	Password string
}

// Endpoint is the stored file_source_endpoint. AllowedHostPatterns is the
// decoded allowed_host_patterns_json and is never nil.
type Endpoint struct {
	BaseURL               string   `json:"baseUrl"`
	APIURL                string   `json:"apiUrl"`
	FallbackURL           string   `json:"fallbackUrl"`
	WorkURLTemplate       string   `json:"workUrlTemplate"`
	RestrictOutboundHosts bool     `json:"restrictOutboundHosts"`
	AllowedHostPatterns   []string `json:"allowedHostPatterns"`
}

// Record is one stored file source as written. A source without an endpoint
// row has empty endpoint fields and the health status "unknown".
type Record struct {
	ID            int64
	Code          string
	DisplayName   string
	SourceType    string
	Priority      int
	Enabled       bool
	Config        Config
	Endpoint      Endpoint
	Credential    Credential
	HealthStatus  string
	LastCheckedAt *string
	// SettingsErr wraps ErrUnreadableSettings when config_json or
	// allowed_host_patterns_json cannot be decoded. Config and Endpoint then
	// hold only what did decode, normalized, and ForUse refuses the record.
	SettingsErr error
}

// ForUse returns the record as a client uses it: an empty API URL falls back
// to the public-site URL. It refuses a record whose stored settings cannot be
// decoded with that record's SettingsErr.
func (r Record) ForUse() (Record, error) {
	if r.SettingsErr != nil {
		return Record{}, r.SettingsErr
	}
	if strings.TrimSpace(r.Endpoint.APIURL) == "" {
		r.Endpoint.APIURL = r.Endpoint.BaseURL
	}
	return r, nil
}

// Scope selects which sources List reads.
type Scope int

const (
	// AllSources reads every file source, the local library included.
	AllSources Scope = iota
	// RemoteSources reads only sources of a remote type.
	RemoteSources
)

// Querier is satisfied by *sql.DB, *sql.Tx, *sql.Conn, and *sqlutil.DB.
type Querier interface {
	sqlutil.RowQuerier
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const selectRecord = `
	SELECT source.id, source.code, source.display_name, source.source_type, source.priority,
		source.enabled, source.config_json,
		COALESCE(endpoint.base_url, ''), COALESCE(endpoint.api_url, ''), COALESCE(endpoint.fallback_url, ''),
		COALESCE(endpoint.work_url_template, ''), COALESCE(endpoint.restrict_outbound_hosts, 0),
		COALESCE(endpoint.allowed_host_patterns_json, '[]'),
		COALESCE(endpoint.health_status, 'unknown'), endpoint.last_checked_at,
		COALESCE(credential.username, ''), COALESCE(credential.password, '')
	FROM file_source AS source
	LEFT JOIN file_source_endpoint AS endpoint ON endpoint.file_source_id = source.id
	LEFT JOIN file_source_credential AS credential ON credential.file_source_id = source.id`

// Get reads one source. It returns sql.ErrNoRows when no source has the id.
func Get(ctx context.Context, q Querier, id int64) (Record, error) {
	return scan(q.QueryRowContext(ctx, selectRecord+`
	WHERE source.id = ?`, id))
}

// List reads the sources in scope by priority, then id.
func List(ctx context.Context, q Querier, scope Scope) ([]Record, error) {
	query := selectRecord
	args := []any{}
	if scope == RemoteSources {
		query += `
	WHERE source.source_type IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(remoteTypes)), ", ") + `)`
		for _, sourceType := range remoteTypes {
			args = append(args, sourceType)
		}
	}
	rows, err := q.QueryContext(ctx, query+`
	ORDER BY source.priority ASC, source.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	records := []Record{}
	for rows.Next() {
		record, err := scan(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scan(row scanner) (Record, error) {
	var record Record
	var configJSON, allowedHostPatternsJSON string
	var lastCheckedAt sql.NullString
	if err := row.Scan(
		&record.ID,
		&record.Code,
		&record.DisplayName,
		&record.SourceType,
		&record.Priority,
		&record.Enabled,
		&configJSON,
		&record.Endpoint.BaseURL,
		&record.Endpoint.APIURL,
		&record.Endpoint.FallbackURL,
		&record.Endpoint.WorkURLTemplate,
		&record.Endpoint.RestrictOutboundHosts,
		&allowedHostPatternsJSON,
		&record.HealthStatus,
		&lastCheckedAt,
		&record.Credential.Username,
		&record.Credential.Password,
	); err != nil {
		return Record{}, err
	}
	record.LastCheckedAt = sqlutil.String(lastCheckedAt)
	var problems []error
	if err := decodeStored(configJSON, &record.Config); err != nil {
		problems = append(problems, fmt.Errorf("config_json: %w", err))
	}
	NormalizeConfig(&record.Config, record.SourceType)
	if err := decodeStored(allowedHostPatternsJSON, &record.Endpoint.AllowedHostPatterns); err != nil {
		problems = append(problems, fmt.Errorf("allowed_host_patterns_json: %w", err))
	}
	if record.Endpoint.AllowedHostPatterns == nil {
		record.Endpoint.AllowedHostPatterns = []string{}
	}
	if len(problems) > 0 {
		record.SettingsErr = fmt.Errorf("file source %d: %w: %w", record.ID, ErrUnreadableSettings, errors.Join(problems...))
	}
	return record, nil
}

// Execer is satisfied by *sql.DB, *sql.Tx, and *sql.Conn.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// SaveCredential stores a source's sign-in. A credential without a username
// or password removes the stored one, so the source signs in as a guest.
func SaveCredential(ctx context.Context, e Execer, sourceID int64, credential Credential) error {
	if credential.Username == "" && credential.Password == "" {
		_, err := e.ExecContext(ctx, "DELETE FROM file_source_credential WHERE file_source_id = ?", sourceID)
		return err
	}
	_, err := e.ExecContext(ctx, `
		INSERT INTO file_source_credential (file_source_id, username, password, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(file_source_id) DO UPDATE SET
			username = excluded.username,
			password = excluded.password,
			updated_at = excluded.updated_at
	`, sourceID, credential.Username, credential.Password)
	return err
}

// decodeStored decodes one stored JSON setting. An empty value is the
// setting's default; anything else must decode.
func decodeStored(raw string, target any) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), target)
}

// NormalizeConfig applies the stored-config rules for a source type: only a
// source with a catalog declares capabilities, and only the metadata
// capability; only an OpenList source has a root path, always absolute; only
// an OpenList or DLTree source fills cards on its own, caching covers only
// then; only a DLTree source syncs
// on its own and has a sync interval, within bounds; a remote source always
// has a request language.
func NormalizeConfig(config *Config, sourceType string) {
	if sourceType == TypeOpenList {
		config.RootPath = NormalizeRootPath(config.RootPath)
	} else {
		config.RootPath = ""
	}
	if sourceType == TypeOpenList || sourceType == TypeDLTree {
		config.AutoFillCovers = config.AutoFillCovers && config.AutoFillCards
	} else {
		config.AutoFillCards, config.AutoFillCovers = false, false
	}
	if sourceType == TypeDLTree {
		config.SyncIntervalHours = NormalizeSyncIntervalHours(config.SyncIntervalHours)
		config.ScanDepth, config.RequestLanguage, config.SaveRootTemplate = nil, "", ""
	} else {
		config.AutoSync, config.SyncIntervalHours = false, 0
	}
	if !IsRemoteType(sourceType) {
		config.Capabilities = nil
		config.UserAgent = ""
		return
	}
	config.UserAgent = strings.TrimSpace(config.UserAgent)
	if !HasCatalog(sourceType) {
		config.Capabilities = &[]string{}
	} else if config.Capabilities != nil {
		capabilities := []string{}
		for _, capability := range *config.Capabilities {
			if capability == CapabilityMetadata && len(capabilities) == 0 {
				capabilities = append(capabilities, capability)
			}
		}
		config.Capabilities = &capabilities
	}
	raw := strings.TrimSpace(config.RequestLanguage)
	if raw == "" {
		config.RequestLanguage = DefaultRequestLanguage
		return
	}
	config.RequestLanguage = NormalizeRequestLanguage(raw)
}

// MaxUserAgentLength bounds a configured User-Agent.
const MaxUserAgentLength = 512

// ValidUserAgent reports whether a configured User-Agent can be sent as one
// header line: printable ASCII and spaces, at most MaxUserAgentLength bytes.
// The empty value, which keeps the client's own, is valid.
func ValidUserAgent(value string) bool {
	if len(value) > MaxUserAgentLength {
		return false
	}
	for index := 0; index < len(value); index++ {
		if value[index] < 0x20 || value[index] > 0x7e {
			return false
		}
	}
	return true
}

// NormalizeSyncIntervalHours returns an interval between one hour and
// MaxSyncIntervalHours, the default for an unset value.
func NormalizeSyncIntervalHours(hours int) int {
	if hours <= 0 {
		return DefaultSyncIntervalHours
	}
	return min(hours, MaxSyncIntervalHours)
}

// NormalizeRootPath returns a clean absolute server path, "/" for an empty
// value. A path copied from a browser's address bar arrives percent-encoded,
// while the OpenList API takes the plain folder names, so a value that
// decodes to valid UTF-8 is decoded; one that does not decode, like a name
// holding a bare "%", is kept as typed.
func NormalizeRootPath(value string) string {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "%") {
		if decoded, err := url.PathUnescape(value); err == nil && utf8.ValidString(decoded) {
			value = decoded
		}
	}
	value = strings.ReplaceAll(value, "\\", "/")
	return path.Clean("/" + value)
}

var requestLanguagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(?:[-_][A-Za-z0-9]{2,8})*$`)

// NormalizeRequestLanguage canonicalizes a BCP-47-like tag: a lowercase
// language, title-case script, uppercase region, and lowercase variants. An
// empty value is DefaultRequestLanguage; a value that is not a tag is "".
func NormalizeRequestLanguage(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "_", "-"))
	if value == "" {
		return DefaultRequestLanguage
	}
	if !requestLanguagePattern.MatchString(value) {
		return ""
	}
	parts := strings.Split(value, "-")
	parts[0] = strings.ToLower(parts[0])
	for index := 1; index < len(parts); index++ {
		if len(parts[index]) == 4 {
			parts[index] = strings.ToUpper(parts[index][:1]) + strings.ToLower(parts[index][1:])
		} else if len(parts[index]) == 2 || len(parts[index]) == 3 {
			parts[index] = strings.ToUpper(parts[index])
		} else {
			parts[index] = strings.ToLower(parts[index])
		}
	}
	return strings.Join(parts, "-")
}

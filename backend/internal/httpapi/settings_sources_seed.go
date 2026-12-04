package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Remote sources seeded from configuration on a database that has none.

func (s *Server) SeedRemoteSourcesFromConfig(ctx context.Context) error {
	if len(s.cfg.RemoteSourceSeeds) == 0 {
		return nil
	}
	var existing int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM file_source
		WHERE source_type IN ('kikoeru_compatible', 'kikoeru_compatible_number178')
	`).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, seed := range s.cfg.RemoteSourceSeeds {
		normalized, err := normalizeRemoteSourceSeed(seed)
		if err != nil {
			return err
		}
		if normalized == nil {
			continue
		}
		if err := insertRemoteSourceSeed(ctx, tx, *normalized); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type normalizedRemoteSourceSeed struct {
	Code            string
	DisplayName     string
	SourceType      string
	RequestLanguage string
	Priority        int
	Enabled         bool
	BaseURL         string
	APIURL          string
	FallbackURL     string
	WorkURLTemplate string
}

func normalizeRemoteSourceSeed(seed config.RemoteSourceSeed) (*normalizedRemoteSourceSeed, error) {
	sourceType := strings.TrimSpace(seed.SourceType)
	if sourceType == sourceTypeKikoeruCompatible178 || sourceType == historicalMisspelled178Type {
		return nil, fmt.Errorf("remote source type %q is retained for compatibility but disabled for new configuration", sourceType)
	}
	if !sourceHasCatalog(sourceType) {
		sourceType = sourceTypeKikoeruCompatible
	}
	displayName := strings.TrimSpace(seed.DisplayName)
	apiURL := strings.TrimSpace(seed.APIURL)
	if displayName == "" || apiURL == "" {
		return nil, nil
	}
	baseURL := strings.TrimSpace(seed.BaseURL)
	fallbackURL := strings.TrimSpace(seed.FallbackURL)
	requestLanguage := strings.TrimSpace(seed.RequestLanguage)
	if requestLanguage == "" {
		requestLanguage = defaultRemoteRequestLanguage
	} else {
		requestLanguage = filesource.NormalizeRequestLanguage(requestLanguage)
		if requestLanguage == "" {
			return nil, fmt.Errorf("remote source seed has an invalid request language")
		}
	}
	for _, candidate := range []string{apiURL, baseURL, fallbackURL} {
		if candidate == "" {
			continue
		}
		if _, err := outbound.ParseHTTPURL(candidate); err != nil {
			return nil, fmt.Errorf("remote source seed has an invalid endpoint: %w", err)
		}
	}
	if baseURL == "" {
		baseURL = apiURL
	}
	code := stableSourceCode(displayName)
	if code == "" {
		code = slugSourceCode(displayName)
	}
	return &normalizedRemoteSourceSeed{
		Code: code, DisplayName: displayName, SourceType: sourceType,
		RequestLanguage: requestLanguage,
		Priority:        sourcePriority(seed.Priority), Enabled: seed.Enabled,
		BaseURL: baseURL, APIURL: apiURL, FallbackURL: fallbackURL,
		WorkURLTemplate: remoteWorkURLTemplate(seed.WorkURLTemplate),
	}, nil
}

func insertRemoteSourceSeed(ctx context.Context, tx *sql.Tx, seed normalizedRemoteSourceSeed) error {
	sourceID, err := sqlutil.InsertID(ctx, tx, `
		INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES (?, ?, ?, ?, ?, ?)
	`, seed.Code, seed.DisplayName, seed.SourceType, seed.Priority, seed.Enabled, mustJSON(fileSourceConfig{RequestLanguage: seed.RequestLanguage}))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO file_source_endpoint (file_source_id, base_url, api_url, fallback_url, work_url_template)
		VALUES (?, ?, ?, ?, ?)
	`, sourceID, seed.BaseURL, seed.APIURL, seed.FallbackURL, seed.WorkURLTemplate)
	return err
}

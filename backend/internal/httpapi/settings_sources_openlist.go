package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// OpenList source settings: the root folder, its depth, and the write-only
// sign-in a source stores apart from its settings.

type fileSourceCredentialSummary struct {
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
}

// sourceSignsIn reports a source type that stores a credential: an OpenList
// sign-in or a DLTree token.
func sourceSignsIn(sourceType string) bool {
	return sourceType == sourceTypeOpenList || sourceType == sourceTypeDLTree
}

// sourceTypeFixed reports a source type a saved source cannot leave or take:
// its settings mean nothing to another type.
func sourceTypeFixed(sourceType string) bool {
	return sourceType == sourceTypeOpenList || sourceType == sourceTypeDLTree
}

// fileSourceCredentialInput is the sign-in a save sends. A nil password keeps
// the stored one while the username and address stay the same; an empty one
// clears it.
type fileSourceCredentialInput struct {
	Username string  `json:"username"`
	Password *string `json:"password"`
}

const maxSourceCredentialLength = 1024

// validateOpenListSourcePayload requires the server address, a root below
// which works are searched, and a sign-in within bounds.
func validateOpenListSourcePayload(payload *fileSourcePayload) error {
	if payload.Endpoint.APIURL == "" && payload.Endpoint.BaseURL == "" {
		return errors.New("endpoint.baseUrl is required")
	}
	if payload.Endpoint.APIURL == "" {
		payload.Endpoint.APIURL = payload.Endpoint.BaseURL
	}
	if payload.Endpoint.BaseURL == "" {
		payload.Endpoint.BaseURL = payload.Endpoint.APIURL
	}
	if strings.ContainsFunc(payload.Config.RootPath, unicode.IsControl) || len(payload.Config.RootPath) > 1024 {
		return errors.New("config.rootPath must be a server folder path")
	}
	if payload.Config.ScanDepth != nil && (*payload.Config.ScanDepth < 1 || *payload.Config.ScanDepth > openlist.MaxScanDepth) {
		return fmt.Errorf("config.scanDepth must be between 1 and %d", openlist.MaxScanDepth)
	}
	if credential := payload.Credential; credential != nil {
		if len(credential.Username) > maxSourceCredentialLength || strings.ContainsFunc(credential.Username, unicode.IsControl) {
			return errors.New("credential.username is not valid")
		}
		if credential.Password != nil && (len(*credential.Password) > maxSourceCredentialLength || strings.ContainsFunc(*credential.Password, unicode.IsControl)) {
			return errors.New("credential.password is not valid")
		}
	}
	return nil
}

// saveFileSourceCredentialTx stores an OpenList source's sign-in or a DLTree
// source's token, which is a password without a username. A save that sends
// no password keeps the stored one only while the username and the address it
// was entered for stay the same.
func saveFileSourceCredentialTx(ctx context.Context, tx *sql.Tx, id int64, payload fileSourcePayload, previous *filesource.Record) error {
	if !sourceSignsIn(payload.SourceType) {
		return filesource.SaveCredential(ctx, tx, id, filesource.Credential{})
	}
	input := fileSourceCredentialInput{}
	if payload.Credential != nil {
		input = *payload.Credential
	} else if previous != nil {
		input.Username = previous.Credential.Username
	}
	stored := filesource.Credential{Username: input.Username}
	if input.Password != nil {
		stored.Password = *input.Password
	} else if previous != nil && previous.Credential.Username == input.Username && previous.Endpoint.APIURL == payload.Endpoint.APIURL {
		stored.Password = previous.Credential.Password
	}
	return filesource.SaveCredential(ctx, tx, id, stored)
}

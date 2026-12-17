package record

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const markerName = ".kikoto-record"

// markerVersion starts every marker; the root's identity follows it.
const markerVersion = "kikoto-record-v1"

// markerMaxBytes bounds the marker read.
const markerMaxBytes = 256

var errInvalidMarker = errors.New("record root marker is invalid")

// readMarker returns the identity in the root's marker. found is false when
// there is no marker. A link, a non-regular file, an oversized file, or
// content other than the version and one identity is errInvalidMarker.
func readMarker(root string) (id string, found bool, err error) {
	path := filepath.Join(root, markerName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() || info.Size() > markerMaxBytes {
		return "", true, errInvalidMarker
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", true, err
	}
	fields := strings.Fields(string(content))
	if len(fields) != 2 || fields[0] != markerVersion {
		return "", true, errInvalidMarker
	}
	return fields[1], true, nil
}

// writeMarker records id in the root's marker. The marker is written beside
// its final name and renamed into place, so a reader sees a whole marker.
func writeMarker(root, id string) error {
	temporary := filepath.Join(root, markerName+".tmp")
	if err := os.WriteFile(temporary, []byte(markerVersion+" "+id+"\n"), 0o644); err != nil {
		return err
	}
	if err := os.Rename(temporary, filepath.Join(root, markerName)); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func newMarkerID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

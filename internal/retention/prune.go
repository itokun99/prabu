package retention

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxAge is how long a delegated OMO session file may sit unused before
// prabu prunes it. Sessions under the prabu-v2 bridge delegation
// directory are the only thing this pruning ever touches.
const MaxAge = 30 * 24 * time.Hour

// CutoffEnv lets tests move the retention horizon without waiting thirty
// real days.
const CutoffEnv = "PRABU_RETENTION_CUTOFF"

// PruneStaleSessions removes session files under sessionDir that have not
// been modified within MaxAge. It returns the pruned paths. The directory
// itself, sibling directories, and anything prabu does not recognize as a
// session artifact are never touched. A missing directory is a no-op:
// retention is idempotent and safe on a fresh host.
func PruneStaleSessions(sessionDir string, now time.Time) ([]string, error) {
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan OMO session directory %s: %w", sessionDir, err)
	}
	cutoff := now.Add(-MaxAge)
	var pruned []string
	var failures []error
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			failures = append(failures, fmt.Errorf("inspect %s: %w", entry.Name(), err))
			continue
		}
		if !pruneable(info) || info.ModTime().After(cutoff) {
			continue
		}
		path := filepath.Join(sessionDir, entry.Name())
		if err := os.RemoveAll(path); err != nil {
			failures = append(failures, fmt.Errorf("prune %s: %w", path, err))
			continue
		}
		pruned = append(pruned, path)
	}
	return pruned, errors.Join(failures...)
}

// pruneable reports whether an entry inside the session directory is a
// session artifact: the per-session .jsonl transcripts, their sibling
// -artifacts directories, and OMO's session index files. Anything else
// (for example an unknown file a user dropped in) is left alone.
func pruneable(info fs.FileInfo) bool {
	name := info.Name()
	switch {
	case info.IsDir():
		return strings.HasSuffix(name, "-artifacts")
	case strings.HasSuffix(name, ".jsonl"):
		return true
	case name == ".session-summaries.index":
		return true
	default:
		return false
	}
}

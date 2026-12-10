package ops

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// A full backup is the database snapshot <file> with its manifest
// <file>.json, plus:
//   - <file>.secret-key: the generated secrets key (playhead.secret-key) that
//     seals the Spotify refresh token. It is left out when the key comes
//     from configuration (secrets.key or secrets.key_file); the manifest then
//     says "external" and the operator backs that key up where it lives.

// Secret key states in the manifest.
const (
	KeyIncluded = "included"
	KeyExternal = "external"
	KeyAbsent   = "absent"
)

// BackupOptions configure a full backup.
type BackupOptions struct {
	ServerVersion string
	// SecretKeyFile is the generated key file beside the database.
	SecretKeyFile string
	// ExternalKey is true when secrets.key or secrets.key_file is set: the
	// key is not in the data directory and is not copied.
	ExternalKey bool
}

// SecretKeyPath names a backup's secret key companion.
func SecretKeyPath(backup string) string { return backup + ".secret-key" }

// BackupAll writes the database snapshot and the secret key. dst and its
// companions must not exist.
func BackupAll(ctx context.Context, src, dst string, o BackupOptions) (*Manifest, error) {
	for _, p := range []string{SecretKeyPath(dst)} {
		if _, err := os.Lstat(p); err == nil {
			return nil, fmt.Errorf("backup target %s already exists", p)
		}
	}
	m, err := Backup(ctx, src, dst, o.ServerVersion)
	if err != nil {
		return nil, err
	}
	m.SecretKey = KeyAbsent
	switch {
	case o.ExternalKey:
		m.SecretKey = KeyExternal
	case o.SecretKeyFile != "":
		if _, err := os.Stat(o.SecretKeyFile); err == nil {
			if err := copyFile(o.SecretKeyFile, SecretKeyPath(dst)); err != nil {
				return nil, fmt.Errorf("copy secret key: %w", err)
			}
			m.SecretKey = KeyIncluded
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(dst+".json", b, 0o600); err != nil {
		return nil, err
	}
	return m, nil
}

// RestoreOptions configure a full restore.
type RestoreOptions struct {
	// SecretKeyFile is where the generated key lives (beside the database).
	SecretKeyFile string
	// ExternalKey is true when secrets.key or secrets.key_file is set.
	ExternalKey bool
}

// RestoreResult says what a restore replaced. Moved paths keep the previous
// files (nothing is deleted).
type RestoreResult struct {
	MovedDatabase string
	MovedKey      string
	KeyRestored   bool
	// Notes are instructions for the operator.
	Notes []string
}

// RestoreAll installs the database and the secret key of a backup. The server must be stopped. A backup without companions (an
// older or database-only backup) restores the database only.
func RestoreAll(ctx context.Context, src, dst string, o RestoreOptions) (*RestoreResult, error) {
	var m Manifest
	if b, err := os.ReadFile(src + ".json"); err == nil { //nolint:gosec // operator-supplied path
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("manifest: %w", err)
		}
	}
	keyFile := SecretKeyPath(src)
	_, keyErr := os.Stat(keyFile)
	if m.SecretKey == KeyIncluded && keyErr != nil {
		return nil, fmt.Errorf("the manifest lists a secret key, but %s is missing; without it sealed secrets cannot be read", keyFile)
	}
	res := &RestoreResult{}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	moved, err := Restore(ctx, src, dst)
	res.MovedDatabase = moved
	if err != nil {
		return res, err
	}
	if keyErr == nil {
		switch {
		case o.ExternalKey:
			res.Notes = append(res.Notes, fmt.Sprintf("this backup carries a generated secret key (%s), but secrets.key or secrets.key_file is "+
				"set: point that setting at the backup's key, or unset it to use the key restored beside the database", keyFile))
			fallthrough
		default:
			same, err := sameFile(keyFile, o.SecretKeyFile)
			if err != nil {
				return res, err
			}
			if !same {
				if _, err := os.Stat(o.SecretKeyFile); err == nil {
					res.MovedKey = o.SecretKeyFile + ".replaced-" + stamp
					if err := os.Rename(o.SecretKeyFile, res.MovedKey); err != nil {
						return res, fmt.Errorf("move current secret key aside: %w", err)
					}
				}
				if err := copyFile(keyFile, o.SecretKeyFile); err != nil {
					return res, fmt.Errorf("install secret key: %w", err)
				}
			}
			res.KeyRestored = true
		}
	} else if m.SecretKey == KeyExternal {
		res.Notes = append(res.Notes, "the backed-up server took its secret key from secrets.key or secrets.key_file; configure the same key, "+
			"or the Spotify connection cannot be read and must be made again")
	}
	return res, nil
}

func sameFile(a, b string) (bool, error) {
	x, err := os.ReadFile(a) //nolint:gosec // operator-supplied path
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b) //nolint:gosec // data path
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(x, y) == 1, nil
}

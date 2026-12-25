package hoard

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Version history: when a file is replaced under the same asset (same name,
// new content) the old content is kept as a version. The asset keeps its id,
// its metadata and its project usage; older contents can be listed, compared
// and restored. Only the last MaxVersionsPerFile contents of each file name
// are kept. Versions are not part of asset.json, so an index rebuilt from
// sidecars starts without them (the bytes stay in assets/<id>/versions/).

// MaxVersionsPerFile bounds how many older contents are kept per file name.
const MaxVersionsPerFile = 20

var reVersionID = regexp.MustCompile(`^ver_[0-9a-z]{12}$`)

// ValidVersionID reports whether id has the shape of a version id.
func ValidVersionID(id string) bool { return reVersionID.MatchString(id) }

// FileVersion is an earlier content of a file of an asset.
type FileVersion struct {
	ID         string `json:"id"`
	Filename   string `json:"filename"`
	Mime       string `json:"mime"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Kind       string `json:"kind"`
	CreatedAt  string `json:"created_at"`            // when this content was stored
	ReplacedAt string `json:"replaced_at"`           // when newer content took its place
	ReplacedBy string `json:"replaced_by,omitempty"` // who replaced it
}

// VersionList is the history of one asset, newest replacement first.
type VersionList struct {
	Items []FileVersion `json:"items"`
	Limit int           `json:"limit_per_file"`
}

// VersionComparison sets one version against the file that carries its name now.
type VersionComparison struct {
	Version    FileVersion `json:"version"`
	Current    *File       `json:"current,omitempty"` // nil when no file of that name exists any more
	Identical  bool        `json:"identical"`         // same SHA-256 as the current file
	SizeDelta  int64       `json:"size_delta"`        // current minus version, bytes
	SizeChange string      `json:"size_change,omitempty"`
	Resized    bool        `json:"resized"` // image dimensions differ
	Summary    string      `json:"summary"`
}

func (s *Service) versionDir(assetID, versionID string) string {
	return filepath.Join(s.assetDir(assetID), "versions", versionID)
}

// archiveFile keeps the current content of src as a new version: a hard link
// where the filesystem allows it (the new content then replaces the name
// without touching the old inode), otherwise a copy.
func (s *Service) archiveFile(assetID string, old File, src string) (*FileVersion, error) {
	v := &FileVersion{
		ID: newID("ver"), Filename: old.Filename, Mime: old.Mime, Size: old.Size, SHA256: old.SHA256,
		Width: old.Width, Height: old.Height, Kind: old.Kind, CreatedAt: old.CreatedAt,
		ReplacedAt: now(),
	}
	dir := s.versionDir(assetID, v.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, old.Filename)
	if err := os.Link(src, dst); err != nil {
		if err := copyFile(src, dst); err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
	}
	return v, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

// insertVersion stores a version row and drops the versions of that file name
// beyond MaxVersionsPerFile. It returns the ids whose bytes must be removed
// from disk once the transaction has committed.
func insertVersion(ctx context.Context, tx *sql.Tx, assetID string, v *FileVersion, actor string) ([]string, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO file_versions(id, asset_id, filename, mime, size, sha256, width, height, created_at, replaced_at, replaced_by)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, assetID, v.Filename, v.Mime, v.Size, v.SHA256, v.Width, v.Height, v.CreatedAt, v.ReplacedAt, actor); err != nil {
		return nil, err
	}
	v.ReplacedBy = actor
	rows, err := tx.QueryContext(ctx, `SELECT id FROM file_versions WHERE asset_id = ? AND filename = ? COLLATE NOCASE
		ORDER BY replaced_at DESC, rowid DESC LIMIT -1 OFFSET ?`, assetID, v.Filename, MaxVersionsPerFile)
	if err != nil {
		return nil, err
	}
	var drop []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		drop = append(drop, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM file_versions WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	return drop, nil
}

func (s *Service) removeVersionDirs(assetID string, ids []string) {
	for _, id := range ids {
		if ValidVersionID(id) {
			if err := os.RemoveAll(s.versionDir(assetID, id)); err != nil {
				s.log.Warn("remove version", "asset", assetID, "version", id, "err", err)
			}
		}
	}
}

const versionCols = `id, filename, mime, size, sha256, width, height, created_at, replaced_at, replaced_by`

func scanVersion(r scanner) (FileVersion, error) {
	var v FileVersion
	err := r.Scan(&v.ID, &v.Filename, &v.Mime, &v.Size, &v.SHA256, &v.Width, &v.Height, &v.CreatedAt, &v.ReplacedAt, &v.ReplacedBy)
	v.Kind = PreviewKind(v.Filename)
	return v, err
}

// ListVersions returns the older contents of an asset's files, newest
// replacement first.
func (s *Service) ListVersions(ctx context.Context, assetID string) (*VersionList, error) {
	if !ValidAssetID(assetID) {
		return nil, fmt.Errorf("asset %q: %w", assetID, ErrNotFound)
	}
	if _, err := s.GetAsset(ctx, assetID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+versionCols+` FROM file_versions WHERE asset_id = ? ORDER BY replaced_at DESC, rowid DESC`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &VersionList{Items: []FileVersion{}, Limit: MaxVersionsPerFile}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, rows.Err()
}

func (s *Service) getVersion(ctx context.Context, assetID, versionID string) (*FileVersion, error) {
	if !ValidAssetID(assetID) || !ValidVersionID(versionID) {
		return nil, fmt.Errorf("version %q: %w", versionID, ErrNotFound)
	}
	v, err := scanVersion(s.db.QueryRowContext(ctx, `SELECT `+versionCols+` FROM file_versions WHERE id = ? AND asset_id = ?`, versionID, assetID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("version %q: %w", versionID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// OpenVersion opens the stored bytes of a version. The path comes from the
// index, never from the caller.
func (s *Service) OpenVersion(ctx context.Context, assetID, versionID string) (*os.File, *FileVersion, error) {
	v, err := s.getVersion(ctx, assetID, versionID)
	if err != nil {
		return nil, nil, err
	}
	fh, err := os.Open(filepath.Join(s.versionDir(assetID, v.ID), v.Filename))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("version %q: file is gone: %w", versionID, ErrNotFound)
		}
		return nil, nil, err
	}
	return fh, v, nil
}

// CompareVersion describes how a version differs from the file that carries
// its name now. Images additionally report changed dimensions; the web UI
// shows the two pictures side by side.
func (s *Service) CompareVersion(ctx context.Context, assetID, versionID string) (*VersionComparison, error) {
	v, err := s.getVersion(ctx, assetID, versionID)
	if err != nil {
		return nil, err
	}
	a, err := s.GetAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	c := &VersionComparison{Version: *v}
	for i := range a.Files {
		if strings.EqualFold(a.Files[i].Filename, v.Filename) {
			c.Current = &a.Files[i]
			break
		}
	}
	if c.Current == nil {
		c.Summary = "No file named " + v.Filename + " exists now; restoring brings this version back."
		return c, nil
	}
	c.Identical = c.Current.SHA256 == v.SHA256
	c.SizeDelta = c.Current.Size - v.Size
	c.Resized = c.Current.Width != v.Width || c.Current.Height != v.Height
	switch {
	case c.Identical:
		c.Summary = "Same content as the current file."
	case c.Resized && v.Width > 0:
		c.Summary = fmt.Sprintf("Different content; dimensions %dx%d, now %dx%d; %+d bytes.", v.Width, v.Height, c.Current.Width, c.Current.Height, c.SizeDelta)
	default:
		c.Summary = fmt.Sprintf("Different content; %+d bytes.", c.SizeDelta)
	}
	return c, nil
}

// RestoreVersion makes an older content the current file again. The content
// that is current now becomes a version itself, so a restore can be undone.
// The restored file gets a new file id.
func (s *Service) RestoreVersion(ctx context.Context, assetID, versionID string) (*Asset, error) {
	fh, v, err := s.OpenVersion(ctx, assetID, versionID)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	res, err := s.AddFile(ctx, assetID, v.Filename, fh, 0)
	if err != nil {
		return nil, err
	}
	// The restored content is current again: it no longer is a version.
	drop := func() {
		unlock := s.lockAssets(assetID)
		defer unlock()
		if r, err := s.db.ExecContext(ctx, `DELETE FROM file_versions WHERE id = ? AND asset_id = ?`, v.ID, assetID); err == nil {
			if n, _ := r.RowsAffected(); n > 0 {
				s.removeVersionDirs(assetID, []string{v.ID})
			}
		}
	}
	drop()
	s.record(ctx, nil, "asset.file", assetID, res.File.ID, "restored an earlier version of "+v.Filename)
	return s.GetAsset(ctx, assetID)
}

// DeleteVersion removes one stored version for good (to free space).
func (s *Service) DeleteVersion(ctx context.Context, assetID, versionID string) error {
	v, err := s.getVersion(ctx, assetID, versionID)
	if err != nil {
		return err
	}
	unlock := s.lockAssets(assetID)
	defer unlock()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM file_versions WHERE id = ? AND asset_id = ?`, v.ID, assetID); err != nil {
		return err
	}
	s.removeVersionDirs(assetID, []string{v.ID})
	s.record(ctx, nil, "asset.file", assetID, v.ID, "deleted an earlier version of "+v.Filename)
	return nil
}

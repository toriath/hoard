package hoard

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReplacingAFileKeepsAVersion(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	v1 := pngBytes(t, 4, 4, color.White)
	v2 := pngBytes(t, 8, 8, color.Black)
	a := mustAsset(t, s, AssetInput{Name: ptr("coin")}, "coin.png", v1)

	// Same content again is not a new version.
	if _, err := s.AddFile(ctx, a.ID, "coin.png", bytes.NewReader(v1), 0); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListVersions(ctx, a.ID); len(l.Items) != 0 {
		t.Fatalf("identical upload kept %d versions", len(l.Items))
	}

	if _, err := s.AddFile(ctx, a.ID, "coin.png", bytes.NewReader(v2), 0); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListVersions(ctx, a.ID)
	if err != nil || len(l.Items) != 1 {
		t.Fatalf("versions = %+v, %v", l, err)
	}
	ver := l.Items[0]
	if ver.Width != 4 || ver.Filename != "coin.png" || ver.ReplacedAt == "" {
		t.Errorf("version = %+v", ver)
	}
	fh, _, err := s.OpenVersion(ctx, a.ID, ver.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(fh)
	fh.Close()
	if !bytes.Equal(got, v1) {
		t.Error("version holds different bytes than the replaced file")
	}

	c, err := s.CompareVersion(ctx, a.ID, ver.ID)
	if err != nil || c.Identical || !c.Resized || c.Current == nil || c.Current.Width != 8 {
		t.Errorf("compare = %+v, %v", c, err)
	}

	// Restore swaps: the black picture becomes a version, the white one is current.
	restored, err := s.RestoreVersion(ctx, a.ID, ver.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID != a.ID || len(restored.Files) != 1 || restored.Files[0].Width != 4 {
		t.Fatalf("restored = %+v", restored.Files)
	}
	l, _ = s.ListVersions(ctx, a.ID)
	if len(l.Items) != 1 || l.Items[0].Width != 8 || l.Items[0].ID == ver.ID {
		t.Errorf("after restore: %+v", l.Items)
	}
	if _, err := os.Stat(s.versionDir(a.ID, ver.ID)); !os.IsNotExist(err) {
		t.Error("restored version's bytes were not removed")
	}
	cur, _ := os.ReadFile(filepath.Join(s.assetDir(a.ID), "files", "coin.png"))
	if !bytes.Equal(cur, v1) {
		t.Error("current file is not the restored content")
	}
}

func TestVersionLimitAndPurge(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	a := mustAsset(t, s, AssetInput{Name: ptr("x")}, "x.bin", []byte("0"))
	for i := 1; i <= MaxVersionsPerFile+5; i++ {
		if _, err := s.AddFile(ctx, a.ID, "x.bin", bytes.NewReader([]byte{byte('0' + i%10), byte(i)}), 0); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := s.ListVersions(ctx, a.ID)
	if len(l.Items) != MaxVersionsPerFile {
		t.Fatalf("kept %d versions, want %d", len(l.Items), MaxVersionsPerFile)
	}
	entries, _ := os.ReadDir(filepath.Join(s.assetDir(a.ID), "versions"))
	if len(entries) != MaxVersionsPerFile {
		t.Errorf("%d version folders on disk", len(entries))
	}

	// Deleting one version removes its bytes; a foreign or malformed id is not found.
	if err := s.DeleteVersion(ctx, a.ID, l.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../x", "ver_000000000000", ""} {
		if _, _, err := s.OpenVersion(ctx, a.ID, bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("OpenVersion(%q) = %v", bad, err)
		}
	}
	other := mustAsset(t, s, AssetInput{Name: ptr("y")}, "y.bin", []byte("y"))
	if _, _, err := s.OpenVersion(ctx, other.ID, l.Items[1].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("version of another asset opened: %v", err)
	}

	if _, err := s.Bulk(ctx, BulkOp{IDs: []string{a.ID}, Action: "purge"}); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM file_versions WHERE asset_id = ?`, a.ID).Scan(&n)
	if n != 0 {
		t.Errorf("%d version rows left after purge", n)
	}
}

func TestRestoreAfterFileDeleted(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	a := mustAsset(t, s, AssetInput{Name: ptr("n")}, "n.txt", []byte("one"))
	if _, err := s.AddFile(ctx, a.ID, "n.txt", bytes.NewReader([]byte("two")), 0); err != nil {
		t.Fatal(err)
	}
	a, _ = s.GetAsset(ctx, a.ID)
	if err := s.DeleteFile(ctx, a.ID, a.Files[0].ID); err != nil {
		t.Fatal(err)
	}
	l, _ := s.ListVersions(ctx, a.ID)
	if len(l.Items) != 1 {
		t.Fatalf("versions = %d", len(l.Items))
	}
	c, _ := s.CompareVersion(ctx, a.ID, l.Items[0].ID)
	if c.Current != nil {
		t.Error("compare found a current file")
	}
	got, err := s.RestoreVersion(ctx, a.ID, l.Items[0].ID)
	if err != nil || len(got.Files) != 1 {
		t.Fatalf("restore: %v %+v", err, got)
	}
}

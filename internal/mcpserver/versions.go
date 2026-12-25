package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addVersionTools registers the version history tools.
func (t *tools) addVersionTools(srv *mcp.Server) {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	no := false
	add := &mcp.ToolAnnotations{DestructiveHint: &no}
	mcp.AddTool(srv, &mcp.Tool{Name: "list_versions", Annotations: ro,
		Description: "Earlier contents of an asset's files. When a file is uploaded again under the same name with different content, hoard keeps the old content as a version (the asset keeps its id; the last 20 per file name are kept). Returns the versions newest replacement first: id, filename, size, sha256, image dimensions, when the content was stored (`created_at`), when it was replaced (`replaced_at`) and by whom. To publish a new version of an existing asset, upload the file again under the same name instead of creating a new asset. Whether a different sha256 is a real change depends on the generator: some tools produce different bytes for the same recipe."},
		t.listVersions)
	mcp.AddTool(srv, &mcp.Tool{Name: "compare_version", Annotations: ro,
		Description: "Set one version against the file that has its name now: identical or not (sha256), size difference, changed image dimensions and a one-line summary. The pictures themselves can be compared side by side in the web UI."},
		t.compareVersion)
	mcp.AddTool(srv, &mcp.Tool{Name: "restore_version", Annotations: add,
		Description: "Make an earlier version the current file again. The content that is current now becomes a version itself, so a restore can be undone with another restore. The restored file gets a new file id; derivatives and atlases of the asset are rebuilt on next use. Only restore when the user asks for it or when you are redoing your own change."},
		t.restoreVersion)
}

type versionIn struct {
	ID        string `json:"id" jsonschema:"asset id, e.g. ast_7k2m9q4x1c8v"`
	VersionID string `json:"version_id" jsonschema:"version id from list_versions, e.g. ver_7k2m9q4x1c8v"`
}

func (t *tools) listVersions(ctx context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, any, error) {
	l, err := t.svc.ListVersions(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	return result(l)
}

func (t *tools) compareVersion(ctx context.Context, _ *mcp.CallToolRequest, in versionIn) (*mcp.CallToolResult, any, error) {
	c, err := t.svc.CompareVersion(ctx, in.ID, in.VersionID)
	if err != nil {
		return nil, nil, err
	}
	return result(c)
}

func (t *tools) restoreVersion(ctx context.Context, _ *mcp.CallToolRequest, in versionIn) (*mcp.CallToolResult, any, error) {
	a, err := t.svc.RestoreVersion(ctx, in.ID, in.VersionID)
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"restored": true, "asset_id": a.ID, "files": a.Files})
}

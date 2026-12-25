package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/toriath/hoard/internal/hoard"
)

func TestVersionHistoryOverHTTPAndMCP(t *testing.T) {
	e := newEnv(t)
	a := e.upload("note.txt", []byte("first"), `{"name":"note"}`)
	put := func(body string) {
		e.do("PUT", "/api/v1/assets/"+a.ID+"/files/note.txt", []byte(body), map[string]string{"Content-Type": "text/plain"}, http.StatusCreated, nil)
	}
	put("second")

	var list hoard.VersionList
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions", nil, nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].Size != 5 {
		t.Fatalf("versions = %+v", list)
	}
	vid := list.Items[0].ID
	res := e.do("GET", "/api/v1/assets/"+a.ID+"/versions/"+vid+"/raw", nil, nil, http.StatusOK, nil)
	body := new(bytes.Buffer)
	body.ReadFrom(res.Body)
	if body.String() != "first" || res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("raw version: %q %v", body.String(), res.Header)
	}
	var cmp hoard.VersionComparison
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions/"+vid+"/compare", nil, nil, http.StatusOK, &cmp)
	if cmp.Identical || cmp.SizeDelta != 1 {
		t.Errorf("compare = %+v", cmp)
	}
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions/ver_nonexistent0/raw", nil, nil, http.StatusNotFound, nil)
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions/..%2Fasset.json/raw", nil, nil, http.StatusNotFound, nil)

	// MCP: list, compare and restore.
	m := newDlvMCP(t, e)
	got := m.call("list_versions", map[string]any{"id": a.ID})
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("list_versions = %v", got)
	}
	if c := m.call("compare_version", map[string]any{"id": a.ID, "version_id": vid}); c["identical"] != false {
		t.Errorf("compare_version = %v", c)
	}
	if r := m.call("restore_version", map[string]any{"id": a.ID, "version_id": vid}); r["restored"] != true {
		t.Errorf("restore_version = %v", r)
	}
	res = e.do("GET", "/api/v1/assets/"+a.ID+"/raw/note.txt", nil, nil, http.StatusOK, nil)
	body.Reset()
	body.ReadFrom(res.Body)
	if body.String() != "first" {
		t.Errorf("after restore: %q", body.String())
	}

	// Restore over HTTP and delete: the second version is the "second" content.
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions", nil, nil, http.StatusOK, &list)
	e.do("POST", "/api/v1/assets/"+a.ID+"/versions/"+list.Items[0].ID+"/restore", "{}", nil, http.StatusOK, nil)
	e.do("GET", "/api/v1/assets/"+a.ID+"/versions", nil, nil, http.StatusOK, &list)
	e.do("DELETE", "/api/v1/assets/"+a.ID+"/versions/"+list.Items[0].ID, nil, nil, http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Errorf("after delete: %+v", list)
	}
}

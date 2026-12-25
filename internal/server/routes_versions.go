package server

import "net/http"

// routesVersions registers the version history of replaced files.
func (s *Server) routesVersions(api, pub route) {
	_ = pub
	api("GET /api/v1/assets/{id}/versions", s.handleListVersions)
	api("GET /api/v1/assets/{id}/versions/{vid}/raw", s.handleVersionRaw)
	api("GET /api/v1/assets/{id}/versions/{vid}/compare", s.handleCompareVersion)
	api("POST /api/v1/assets/{id}/versions/{vid}/restore", s.handleRestoreVersion)
	api("DELETE /api/v1/assets/{id}/versions/{vid}", s.handleDeleteVersion)
}

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) error {
	l, err := s.svc.ListVersions(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, l)
	return nil
}

func (s *Server) handleVersionRaw(w http.ResponseWriter, r *http.Request) error {
	fh, v, err := s.svc.OpenVersion(r.Context(), r.PathValue("id"), r.PathValue("vid"))
	if err != nil {
		return err
	}
	defer fh.Close()
	return s.serveOpened(w, r, fh, v.Mime, v.SHA256, v.Filename, r.URL.Query().Get("download") == "1")
}

func (s *Server) handleCompareVersion(w http.ResponseWriter, r *http.Request) error {
	c, err := s.svc.CompareVersion(r.Context(), r.PathValue("id"), r.PathValue("vid"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, c)
	return nil
}

func (s *Server) handleRestoreVersion(w http.ResponseWriter, r *http.Request) error {
	a, err := s.svc.RestoreVersion(r.Context(), r.PathValue("id"), r.PathValue("vid"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) handleDeleteVersion(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteVersion(r.Context(), r.PathValue("id"), r.PathValue("vid")); err != nil {
		return err
	}
	return s.handleListVersions(w, r)
}

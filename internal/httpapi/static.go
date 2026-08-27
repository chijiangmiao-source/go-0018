package httpapi

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed web/dist/*
var embeddedWeb embed.FS

func (s *Server) static(writer http.ResponseWriter, request *http.Request) {
	name := strings.TrimPrefix(path.Clean(request.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	root, err := fs.Sub(embeddedWeb, "web/dist")
	if err != nil {
		http.Error(writer, "embedded console unavailable", http.StatusInternalServerError)
		return
	}
	payload, err := fs.ReadFile(root, name)
	if err != nil && !strings.Contains(path.Base(name), ".") {
		name = "index.html"
		payload, err = fs.ReadFile(root, name)
	}
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	if contentType := mime.TypeByExtension(path.Ext(name)); contentType != "" {
		writer.Header().Set("Content-Type", contentType)
	}
	if name != "index.html" {
		writer.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(writer, request, name, time.Time{}, bytes.NewReader(payload))
}

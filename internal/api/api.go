// Package api — HTTP-обработчики REST API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/student/linkshort/internal/docs"
	"github.com/student/linkshort/internal/fileio"
	"github.com/student/linkshort/internal/model"
	"github.com/student/linkshort/internal/service"
)

// Publisher отправляет события переходов в брокер сообщений.
type Publisher interface {
	Publish(ctx context.Context, ev model.VisitEvent) error
}

type Handler struct {
	svc     *service.Service
	pub     Publisher
	baseURL string
	log     *slog.Logger
}

type createRequest struct {
	URL  string `json:"url"`
	Code string `json:"code,omitempty"`
}

type linkResponse struct {
	model.Link
	ShortURL string `json:"short_url"`
}

// NewRouter собирает все маршруты приложения.
func NewRouter(svc *service.Service, pub Publisher, baseURL string, log *slog.Logger) http.Handler {
	h := &Handler{svc: svc, pub: pub, baseURL: strings.TrimRight(baseURL, "/"), log: log}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /api/links", h.create)
	mux.HandleFunc("GET /api/links", h.list)
	mux.HandleFunc("GET /api/links/export", h.export)
	mux.HandleFunc("POST /api/links/import", h.importLinks)
	mux.HandleFunc("GET /api/links/{code}", h.get)
	mux.HandleFunc("DELETE /api/links/{code}", h.delete)
	docs.Register(mux)
	mux.HandleFunc("GET /{code}", h.redirect)

	return h.logging(mux)
}

func (h *Handler) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		h.log.Info("request", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
	})
}

func (h *Handler) toResponse(l *model.Link) linkResponse {
	return linkResponse{Link: *l, ShortURL: h.baseURL + "/" + l.Code}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, model.ErrExists):
		writeError(w, http.StatusConflict, "code already taken")
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, "link not found")
	default:
		h.log.Error("internal error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	l, err := h.svc.Shorten(r.Context(), req.URL, req.Code)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, h.toResponse(l))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	links, err := h.svc.List(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	out := make([]linkResponse, 0, len(links))
	for i := range links {
		out = append(out, h.toResponse(&links[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.GetByCode(r.Context(), r.PathValue("code"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(l))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("code")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	links, err := h.svc.List(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="links.json"`)
	if err := fileio.ExportJSON(w, links); err != nil {
		h.log.Error("export failed", "err", err)
	}
}

func (h *Handler) importLinks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	var items []createRequest
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		writeError(w, http.StatusBadRequest, "expected a JSON array")
		return
	}
	imported, skipped := 0, 0
	for _, it := range items {
		if _, err := h.svc.Shorten(r.Context(), it.URL, it.Code); err != nil {
			skipped++
			continue
		}
		imported++
	}
	writeJSON(w, http.StatusOK, map[string]int{"imported": imported, "skipped": skipped})
}

func (h *Handler) redirect(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.GetByCode(r.Context(), r.PathValue("code"))
	if err != nil {
		h.fail(w, err)
		return
	}

	ev := model.VisitEvent{
		Code:      l.Code,
		IP:        clientIP(r),
		UserAgent: r.UserAgent(),
		At:        time.Now(),
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.pub.Publish(ctx, ev); err != nil {
		// Статистика не должна ломать редирект.
		h.log.Error("publish visit failed", "err", err)
	}
	http.Redirect(w, r, l.URL, http.StatusFound)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

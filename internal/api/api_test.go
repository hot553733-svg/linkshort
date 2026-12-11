package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/student/linkshort/internal/model"
	"github.com/student/linkshort/internal/service"
)

type fakeStore struct {
	mu    sync.Mutex
	links map[string]*model.Link
}

func newFakeStore() *fakeStore { return &fakeStore{links: map[string]*model.Link{}} }

func (f *fakeStore) Create(_ context.Context, code, url string) (*model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.links[code]; ok {
		return nil, model.ErrExists
	}
	l := &model.Link{ID: int64(len(f.links) + 1), Code: code, URL: url, CreatedAt: time.Now()}
	f.links[code] = l
	return l, nil
}

func (f *fakeStore) GetByCode(_ context.Context, code string) (*model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l, ok := f.links[code]; ok {
		return l, nil
	}
	return nil, model.ErrNotFound
}

func (f *fakeStore) List(_ context.Context) ([]model.Link, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []model.Link{}
	for _, l := range f.links {
		out = append(out, *l)
	}
	return out, nil
}

func (f *fakeStore) Delete(_ context.Context, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.links[code]; !ok {
		return model.ErrNotFound
	}
	delete(f.links, code)
	return nil
}

type fakePub struct {
	mu     sync.Mutex
	events []model.VisitEvent
}

func (p *fakePub) Publish(_ context.Context, ev model.VisitEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, ev)
	return nil
}

func newTestRouter() (http.Handler, *fakePub) {
	pub := &fakePub{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewRouter(service.New(newFakeStore()), pub, "http://localhost:8080", log), pub
}

func TestCreateAndRedirect(t *testing.T) {
	h, pub := newTestRouter()

	req := httptest.NewRequest("POST", "/api/links", strings.NewReader(`{"url":"https://example.com","code":"abc"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["short_url"] != "http://localhost:8080/abc" {
		t.Fatalf("unexpected short_url: %v", resp["short_url"])
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/abc", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("redirect: expected 302, got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://example.com" {
		t.Fatalf("unexpected Location: %s", loc)
	}
	if len(pub.events) != 1 || pub.events[0].Code != "abc" {
		t.Fatalf("expected one visit event for abc, got %+v", pub.events)
	}
}

func TestCreateInvalidURL(t *testing.T) {
	h, _ := newTestRouter()
	req := httptest.NewRequest("POST", "/api/links", strings.NewReader(`{"url":"not a url"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestDuplicateCode(t *testing.T) {
	h, _ := newTestRouter()
	body := `{"url":"https://example.com","code":"dup"}`
	for i, want := range []int{http.StatusCreated, http.StatusConflict} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/links", strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("attempt %d: expected %d, got %d", i, want, rec.Code)
		}
	}
}

func TestNotFound(t *testing.T) {
	h, _ := newTestRouter()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

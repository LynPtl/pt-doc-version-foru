package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListReposHandlesPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "token T" {
			t.Errorf("Authorization = %q", got)
		}
		page := r.URL.Query().Get("page")
		if page == "1" {
			batch := make([]map[string]any, 0, 100)
			for i := range 100 {
				batch = append(batch, map[string]any{"name": "r" + page + "-" + string(rune('a'+i%26)), "full_name": "u/x"})
			}
			batch[0]["name"] = "docs-001"
			json.NewEncoder(w).Encode(batch)
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"name": "docs-002", "full_name": "u/docs-002"}})
	}))
	defer srv.Close()

	g := NewGitee("u", "T")
	g.BaseURL = srv.URL
	got, err := g.ListRepos(context.Background())
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	if !got["docs-001"] || !got["docs-002"] {
		t.Fatalf("missing repos across pages: %v", got["docs-001"])
	}
}

func TestCreateRepoPostsPrivateWithoutAutoInit(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/user/repos" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&payload)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"name":"docs-001","private":true}`))
	}))
	defer srv.Close()

	g := NewGitee("u", "T")
	g.BaseURL = srv.URL
	if err := g.CreateRepo(context.Background(), "docs-001", true); err != nil {
		t.Fatalf("CreateRepo: %v", err)
	}
	if payload["name"] != "docs-001" || payload["private"] != true || payload["auto_init"] != false {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestCreateRepoMapsAlreadyExists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"Repository name already exists"}`))
	}))
	defer srv.Close()

	g := NewGitee("u", "T")
	g.BaseURL = srv.URL
	err := g.CreateRepo(context.Background(), "docs-001", true)
	if !errors.Is(err, ErrExists) {
		t.Fatalf("want ErrExists, got %v", err)
	}
}

func TestRepoURLIsHTTPSWithGitSuffix(t *testing.T) {
	g := NewGitee("Ptlantern", "T")
	if got := g.RepoURL("docs-001"); got != "https://gitee.com/Ptlantern/docs-001.git" {
		t.Fatalf("RepoURL = %q", got)
	}
}

func TestErrorBodyIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"message":"401 Unauthorized"}`))
	}))
	defer srv.Close()

	g := NewGitee("u", "bad")
	g.BaseURL = srv.URL
	_, err := g.ListRepos(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 in error, got %v", err)
	}
}

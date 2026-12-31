package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hg/gitea-telegram/internal/gitea"
)

type giteaReply struct {
	Status      int
	ContentType string
	Body        string
}

type recordedGiteaRequest struct {
	Method string
	Path   string
	Auth   string
	Body   []byte
}

type fakeGitea struct {
	mu        sync.Mutex
	calls     []recordedGiteaRequest
	responder func(recordedGiteaRequest) giteaReply
}

func (f *fakeGitea) handler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req := recordedGiteaRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body}
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	reply := f.responder(req)
	if reply.Status == 0 {
		reply.Status = http.StatusOK
	}
	if reply.ContentType == "" {
		reply.ContentType = "application/json"
	}
	w.Header().Set("Content-Type", reply.ContentType)
	w.WriteHeader(reply.Status)
	if reply.Body != "" {
		_, _ = io.WriteString(w, reply.Body)
	}
}

func (f *fakeGitea) snapshot() []recordedGiteaRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedGiteaRequest(nil), f.calls...)
}

func giteaJSON(status int, payload any) giteaReply {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return giteaReply{Status: status, Body: string(raw)}
}

func newFakeGitea(t *testing.T, responder func(recordedGiteaRequest) giteaReply) (*gitea.Client, *fakeGitea, *httptest.Server) {
	t.Helper()
	fake := &fakeGitea{responder: responder}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
	return gitea.NewClient(srv.URL+"/", "svc-token"), fake, srv
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadAttachmentDoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/attachment":
			http.Redirect(w, r, "/other", http.StatusFound)
		case "/other":
			t.Error("attachment client followed redirect")
		}
	}))
	defer srv.Close()
	client := gitea.NewClient(srv.URL+"/", "svc-token")
	_, _, err := client.DownloadAttachment(t.Context(), srv.URL+"/attachment")
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("download error = %v, want HTTP 302", err)
	}
}

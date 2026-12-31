package testkit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hg/gitea-telegram/internal/gitea"
)

type GiteaReply struct {
	Status      int
	ContentType string
	Body        string
}

type GiteaRequest struct {
	Method string
	Path   string
	Auth   string
	Body   []byte
}

type Gitea struct {
	mu        sync.Mutex
	calls     []GiteaRequest
	responder func(GiteaRequest) GiteaReply
}

func (f *Gitea) handler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req := GiteaRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body}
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

func (f *Gitea) Calls() []GiteaRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]GiteaRequest(nil), f.calls...)
}

func GiteaJSON(status int, payload any) GiteaReply {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return GiteaReply{Status: status, Body: string(raw)}
}

func NewGitea(t *testing.T, responder func(GiteaRequest) GiteaReply) (*gitea.Client, *Gitea, *httptest.Server) {
	t.Helper()
	fake := &Gitea{responder: responder}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
	return gitea.NewClient(srv.URL+"/", "svc-token"), fake, srv
}

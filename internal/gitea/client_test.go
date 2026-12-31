package gitea

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
	client := NewClient(srv.URL+"/", "svc-token")
	_, _, err := client.DownloadAttachment(t.Context(), srv.URL+"/attachment")
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("download error = %v, want HTTP 302", err)
	}
}

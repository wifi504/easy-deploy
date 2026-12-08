package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestStaticVerificationChecksFileAndHTTP(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("site"), 0644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthy" {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	service := model.Service{Target: dir, StaticHealthFile: "index.html", StaticHealthURL: server.URL + "/healthy"}
	if err := verifyStatic(context.Background(), service); err != nil {
		t.Fatal(err)
	}
	service.StaticHealthURL = server.URL + "/unavailable"
	if verifyStatic(context.Background(), service) == nil {
		t.Fatal("failed HTTP check accepted")
	}
	service.StaticHealthURL = ""
	service.StaticHealthFile = "../outside"
	if verifyStatic(context.Background(), service) == nil {
		t.Fatal("file verification escaped deployment directory")
	}
}

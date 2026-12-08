package artifact

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestOnlyOverlappingIdenticalQueriesAreShared(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(80 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"login":"test"}`))
	}))
	defer server.Close()
	client := New()
	conn := model.Connection{ID: "one", URL: server.URL, Token: "token", Revision: 1}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.Identity(context.Background(), conn); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("expected 1 overlapping call, got %d", calls.Load())
	}
	_, _ = client.Identity(context.Background(), conn)
	if calls.Load() != 2 {
		t.Fatal("result incorrectly cached across cycles")
	}
	conn.Revision++
	_, _ = client.Identity(context.Background(), conn)
	if calls.Load() != 3 {
		t.Fatal("credential revision incorrectly reused")
	}
}

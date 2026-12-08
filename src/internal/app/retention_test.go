package app

import (
	"testing"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestRetentionPreservesActiveRunAndAutomaticAttempts(t *testing.T) {
	a := testApp(t)
	old := time.Now().Add(-60 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	for _, status := range []string{"running", "queued", "succeeded", "failed"} {
		run := model.Run{ID: status, ServiceID: "service", Status: status}
		if err := a.Store.Put("run", run.ID, "service", 0, run); err != nil {
			t.Fatal(err)
		}
		_, err := a.Store.DB.Exec("INSERT INTO logs(scope,owner,run,level,phase,message,at) VALUES('service','service',?,'info','test','old',?)", run.ID, old)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := a.Store.DB.Exec("INSERT INTO attempts(service,source,version,run,attempted) VALUES('service','source','v1','succeeded',1)")
	if err != nil {
		t.Fatal(err)
	}
	a.retain()
	var logs, attempts int
	_ = a.Store.DB.QueryRow("SELECT COUNT(*) FROM logs").Scan(&logs)
	_ = a.Store.DB.QueryRow("SELECT COUNT(*) FROM attempts").Scan(&attempts)
	if logs != 3 || attempts != 1 {
		t.Fatalf("retention lost active logs or deployment deduplication: logs=%d attempts=%d", logs, attempts)
	}
}

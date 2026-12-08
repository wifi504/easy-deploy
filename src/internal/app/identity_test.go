package app

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestClonedIdentityDoesNotReplayOldWork(t *testing.T) {
	a := testApp(t)
	oldID := a.Settings().InstanceID
	service := model.Service{ID: "service", Automatic: true, Current: &model.Snapshot{Version: "v1"}, Revision: 1}
	if err := a.Store.Put("service", service.ID, "", 0, service); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Put("run", "queued", service.ID, 0, model.Run{ID: "queued", ServiceID: service.ID, Status: "queued"}); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"confirmed":true}`))
	response := httptest.NewRecorder()
	if err := a.resetIdentity(response, request); err != nil {
		t.Fatal(err)
	}
	var current model.Service
	var queued model.Run
	_ = a.Store.Get("service", service.ID, &current)
	_ = a.Store.Get("run", "queued", &queued)
	if a.Settings().InstanceID == oldID || current.Automatic || current.NeedsAttention || current.Current != nil || queued.Status != "skipped" {
		t.Fatalf("cloned state was not isolated: service=%+v run=%+v", current, queued)
	}
}

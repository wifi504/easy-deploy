package app

import (
	"net/http"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestRemovedAPIsAreNotAvailable(t *testing.T) {
	a := testApp(t)
	handler := a.Handler(http.NotFoundHandler())
	response := request(t, handler, "POST", "/api/v1/auth/setup", map[string]string{
		"password": "scope-test-password", "token": a.BootToken,
	}, nil, "")
	if response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	cookie := response.Result().Cookies()[0]
	var csrf string
	if err := a.Store.DB.QueryRow("SELECT csrf FROM sessions").Scan(&csrf); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{
		"/api/v1/notifications", "/api/v1/deployment-runs/old/retry",
		"/api/v1/deployment-runs/old/cancel", "/api/v1/deployment-runs/old/container-log",
	} {
		response := request(t, handler, "POST", endpoint, nil, cookie, csrf)
		if response.Code != http.StatusNotFound {
			t.Errorf("removed endpoint %s returned %d", endpoint, response.Code)
		}
	}
}

func TestContainerPackageCannotCreateDeployment(t *testing.T) {
	a := testApp(t)
	service := model.Service{ID: "catalogue", PackageType: "container", Name: "image"}
	if err := a.Store.Put("service", service.ID, "project", 0, service); err != nil {
		t.Fatal(err)
	}
	if _, err := a.enqueue(service, model.Connection{}, "v1", "", "manual"); err == nil {
		t.Fatal("removed container deployment was accepted")
	}
}

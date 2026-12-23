package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDockerContainerPageFiltersBeforePagination(t *testing.T) {
	var items []json.RawMessage
	for i := range 12 {
		items = append(items, json.RawMessage(fmt.Sprintf(`{"Names":"demo-%02d","State":"running","Image":"nginx","Networks":"bridge","Ports":"127.0.0.1:8080->80/tcp"}`, 11-i)))
	}
	items = append(items, json.RawMessage(`{"Names":"other","State":"exited","Image":"busybox"}`))
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/?page=2&image=nginx&ports=published&sort=desc", nil)
	writeDockerContainerPage(ctx, items)
	var result struct {
		Page, Total, TotalPages, ContainerCount int
		HasNext                                 bool
		Items                                   []struct{ Names string }
		Images                                  []string
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || result.Page != 2 || result.Total != 12 || result.TotalPages != 2 ||
		result.ContainerCount != 13 || result.HasNext || len(result.Images) != 2 ||
		len(result.Items) != 2 || result.Items[0].Names != "demo-10" || result.Items[1].Names != "demo-11" {
		t.Fatalf("unexpected container page: %+v", result)
	}
}

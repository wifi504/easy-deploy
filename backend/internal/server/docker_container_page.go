package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

func writeDockerContainerPage(c *gin.Context, items []json.RawMessage) {
	page, size, _, ok := managementPage(c)
	if !ok {
		return
	}
	type container struct {
		ID, Names, Image, State, Ports, Networks string
		raw                                      json.RawMessage
	}
	images := make(map[string]bool)
	networks := make(map[string]bool)
	results := make([]container, 0, len(items))
	running := 0
	query := strings.ToLower(strings.TrimSpace(c.Query("q")))
	state, image, network, ports := c.Query("state"), c.Query("image"), c.Query("network"), c.Query("ports")
	for _, item := range items {
		var row container
		if err := json.Unmarshal(item, &row); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "无法解析 Docker 容器列表"})
			return
		}
		if row.State == "running" {
			running++
		}
		if row.Image != "" {
			images[row.Image] = true
		}
		matchesNetwork := network == ""
		for entry := range strings.SplitSeq(row.Networks, ",") {
			name := strings.TrimSpace(entry)
			if name != "" {
				networks[name] = true
				matchesNetwork = matchesNetwork || name == network
			}
		}
		published := strings.Contains(row.Ports, "->") || strings.Contains(row.Ports, "→")
		if (state != "" && state != "all" && row.State != state) || (image != "" && row.Image != image) || !matchesNetwork ||
			(ports == "published" && !published) || (ports == "unpublished" && published) ||
			(!strings.Contains(strings.ToLower(row.Names), query) && !strings.Contains(strings.ToLower(row.Image), query) && !strings.Contains(strings.ToLower(row.Ports), query)) {
			continue
		}
		row.raw = item
		results = append(results, row)
	}
	slices.SortFunc(results, func(a, b container) int {
		order := strings.Compare(strings.ToLower(a.Names), strings.ToLower(b.Names))
		if order == 0 {
			order = strings.Compare(a.ID, b.ID)
		}
		return order
	})
	page = min(page, max(1, (len(results)+size-1)/size))
	offset := (page - 1) * size
	pageItems := make([]json.RawMessage, 0, size+1)
	for _, row := range results[offset:min(offset+size+1, len(results))] {
		pageItems = append(pageItems, row.raw)
	}
	result := managementPageResult(page, size, len(results), pageItems)
	result["running"] = running
	result["containerCount"] = len(items)
	result["images"] = sortedDockerOptionNames(images)
	result["networks"] = sortedDockerOptionNames(networks)
	c.JSON(http.StatusOK, result)
}

func sortedDockerOptionNames(values map[string]bool) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

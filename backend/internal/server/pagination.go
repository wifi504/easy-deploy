package server

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

const defaultManagementPageSize = 10

func managementPage(c *gin.Context) (page, pageSize, offset int, ok bool) {
	pageSize, err := strconv.Atoi(c.DefaultQuery("pageSize", strconv.Itoa(defaultManagementPageSize)))
	if err != nil || (pageSize != 10 && pageSize != 50 && pageSize != 100) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "每页条数必须是 10、50 或 100"})
		return 0, 0, 0, false
	}
	page, err = strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > int(^uint(0)>>1)/pageSize {
		c.JSON(http.StatusBadRequest, gin.H{"error": "页码无效"})
		return 0, 0, 0, false
	}
	return page, pageSize, (page - 1) * pageSize, true
}

func writeManagementPage[T any](c *gin.Context, page, pageSize, total int, items []T) {
	c.JSON(http.StatusOK, managementPageResult(page, pageSize, total, items))
}

func managementPageResult[T any](page, pageSize, total int, items []T) gin.H {
	hasNext := len(items) > pageSize
	if hasNext {
		items = items[:pageSize]
	}
	pages := total / pageSize
	if total%pageSize != 0 {
		pages++
	}
	return gin.H{"items": items, "page": page, "pageSize": pageSize, "hasNext": hasNext, "total": total, "totalPages": pages}
}

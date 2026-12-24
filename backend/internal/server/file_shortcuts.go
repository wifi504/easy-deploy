package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func (m *fileManager) registerFileShortcuts(group *gin.RouterGroup, store *auth.Store) {
	group.PATCH("/shortcuts/order", func(c *gin.Context) {
		var input struct {
			Source string `json:"source" binding:"required"`
			Target string `json:"target" binding:"required"`
			After  bool   `json:"after"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要移动的快捷项和目标位置"})
			return
		}
		if err := store.MoveFileShortcut(c.Request.Context(), input.Source, input.Target, input.After); err != nil {
			writeFileError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.GET("/shortcuts", func(c *gin.Context) {
		shortcuts, err := store.FileShortcuts(c.Request.Context())
		if err != nil {
			authError(c, err)
			return
		}
		c.JSON(http.StatusOK, shortcuts)
	})
	group.PUT("/shortcuts", func(c *gin.Context) {
		var input auth.FileShortcut
		if err := c.ShouldBindJSON(&input); err != nil || utf8.RuneCountInString(input.Alias) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "别名最多 100 个字符"})
			return
		}
		name, err := managedPath(input.Path)
		if err != nil {
			writeFileError(c, err)
			return
		}
		root, err := os.OpenRoot(m.base)
		if err != nil {
			writeFileError(c, err)
			return
		}
		defer root.Close()
		info, err := regularOrDirectory(root, name)
		if err == nil && !info.IsDir() {
			err = errFileType
		}
		if err != nil {
			writeFileError(c, err)
			return
		}
		input.Path = path.Join("/", filepath.ToSlash(name))
		input.Alias = strings.TrimSpace(input.Alias)
		if err := store.SaveFileShortcut(c.Request.Context(), input); err != nil {
			authError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.DELETE("/shortcuts", func(c *gin.Context) {
		name, err := managedPath(c.Query("path"))
		if err != nil {
			writeFileError(c, err)
			return
		}
		if err := store.RemoveFileShortcut(c.Request.Context(), path.Join("/", filepath.ToSlash(name))); err != nil {
			authError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}

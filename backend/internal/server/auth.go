package server

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/version"
)

const sessionCookie = "easy_deploy_session"

var validUsername = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

type credentials struct {
	Code     string `json:"code"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func registerAuth(api *gin.RouterGroup, store *auth.Store) {
	protection := http.NewCrossOriginProtection()
	group := api.Group("/auth", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if err := protection.Check(c.Request); err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "不允许跨站请求"})
		}
	})
	group.GET("/status", func(c *gin.Context) {
		ctx := c.Request.Context()
		setup, err := store.NeedsSetup(ctx)
		if err != nil {
			authError(c, err)
			return
		}
		var user *auth.User
		if token, err := c.Cookie(sessionCookie); err == nil {
			user, err = store.CurrentUser(ctx, token)
			if err != nil {
				authError(c, err)
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"setupRequired": setup, "user": user, "version": version.Current()})
	})
	group.POST("/setup", func(c *gin.Context) {
		input, ok := readCredentials(c)
		if !ok {
			return
		}
		if !validUsername.MatchString(input.Username) || utf8.RuneCountInString(input.Password) < 12 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "用户名须为 3–32 位字母、数字、点、下划线或短横线，密码至少 12 个字符"})
			return
		}
		switch err := store.Setup(c.Request.Context(), input.Code, input.Username, input.Password); {
		case errors.Is(err, auth.ErrInitialized):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		case errors.Is(err, auth.ErrActivation):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case err != nil:
			authError(c, err)
		default:
			logging.AppAuth.Info("通过安装初始化码创建首位管理员")
			c.Status(http.StatusCreated)
		}
	})
	group.POST("/login", func(c *gin.Context) {
		input, ok := readCredentials(c)
		if !ok {
			return
		}
		user, token, err := store.Login(c.Request.Context(), input.Username, input.Password)
		switch {
		case errors.Is(err, auth.ErrCredentials):
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		case err != nil:
			authError(c, err)
		default:
			writeSessionCookie(c, token, int(auth.SessionLifetime.Seconds()))
			logging.AppAuth.Info("用户登录，用户 ID %d", user.ID)
			c.JSON(http.StatusOK, user)
		}
	})
	group.POST("/logout", func(c *gin.Context) {
		if token, err := c.Cookie(sessionCookie); err == nil {
			if err := store.Logout(c.Request.Context(), token); err != nil {
				authError(c, err)
				return
			}
		}
		writeSessionCookie(c, "", -1)
		c.Status(http.StatusNoContent)
	})
}

func sessionUser(c *gin.Context, store *auth.Store) (*auth.User, error) {
	token, err := c.Cookie(sessionCookie)
	if err != nil {
		return nil, nil
	}
	return store.CurrentUser(c.Request.Context(), token)
}

func readCredentials(c *gin.Context) (credentials, bool) {
	var input credentials
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || len(input.Password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求无效，密码最多 72 字节"})
		return credentials{}, false
	}
	input.Username = strings.TrimSpace(input.Username)
	return input, true
}

func writeSessionCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: token, MaxAge: maxAge, Path: "/api/v1",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func authError(c *gin.Context, err error) {
	logging.AppAuth.Error("认证请求失败：%v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "认证服务暂不可用"})
}

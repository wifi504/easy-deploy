package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/management"
)

type sshChange struct {
	PasswordAuth  string `json:"passwordAuth"`
	PublicKeyAuth string `json:"publicKeyAuth"`

	SystemPassword string `json:"systemPassword"`
	PublicKey      string `json:"publicKey"`
	Fingerprint    string `json:"fingerprint"`
	Challenge      string `json:"challenge"`
	Signature      string `json:"signature"`
	RootLogin      string `json:"rootLogin"`
	Port           int    `json:"port"`
	management.DeleteAccountRequest
	SudoEnabled *bool `json:"enabled"`
}

func registerSSH(api *gin.RouterGroup, store *auth.Store, policy *management.PolicyManager) {
	type keyChallenge struct {
		account string
		token   string
		expires time.Time
	}
	var challengeLock sync.Mutex
	challenges := make(map[int64]keyChallenge)
	protection := http.NewCrossOriginProtection()
	group := api.Group("/ssh", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if err := protection.Check(c.Request); err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "不允许跨站请求"})
			return
		}
		user, err := sessionUser(c, store)
		if err != nil {
			authError(c, err)
			c.Abort()
			return
		}
		if user == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
			return
		}
		allowed, err := store.IsHostAdmin(c.Request.Context(), user.ID)
		if err != nil {
			authError(c, err)
			c.Abort()
			return
		}
		if !allowed {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "仅主机管理员可以使用 SSH 管理"})
			return
		}
		c.Set("sshUser", user)
	})
	group.GET("/status", func(c *gin.Context) {
		ctx := c.Request.Context()
		status, err := management.InspectSSH(ctx)
		if err != nil {
			authError(c, err)
			return
		}
		var pending *time.Time
		if policy != nil {
			deadline, err := policy.Pending()
			if err != nil {
				authError(c, err)
				return
			}
			if !deadline.IsZero() {
				pending = &deadline
			}
		}
		c.JSON(http.StatusOK, gin.H{"ssh": status, "pendingUntil": pending})
	})
	group.GET("/users/:name/keys", func(c *gin.Context) {
		keyOperation(c, nil)
	})
	group.POST("/users", func(c *gin.Context) {
		var input management.NewAccount
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 30*time.Second)
		defer cancel()
		actor := c.MustGet("sshUser").(*auth.User)
		account, err := management.CreateAccount(ctx, input)
		if err != nil {
			logging.AppSSH.Info("面板用户 ID %d，创建系统用户 %q 失败", actor.ID, input.Name)
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		logging.AppSSH.Info("面板用户 ID %d，创建系统用户 %q（UID %d）", actor.ID, account.Name, account.UID)
		c.JSON(http.StatusCreated, account)
	})
	group.POST("/users/:name/:operation", func(c *gin.Context) {
		operation := c.Param("operation")
		var input sshChange
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		user := c.MustGet("sshUser").(*auth.User)
		switch operation {
		case "sudo":
			err := management.SetAccountSudo(c.Request.Context(), c.Param("name"), management.SudoAccountRequest{UID: input.UID, Enabled: input.SudoEnabled})
			logging.AppSSH.Info("面板用户 ID %d，变更系统用户 %q 的 sudo 组身份，成功 %t", user.ID, c.Param("name"), err == nil)
			if err != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			c.Status(http.StatusNoContent)
			return
		case "delete":
			ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 20*time.Second)
			defer cancel()
			err := management.DeleteAccount(ctx, c.Param("name"), input.DeleteAccountRequest)
			logging.AppSSH.Info("面板用户 ID %d，删除系统用户 %q，清理家目录 %t，成功 %t",
				user.ID, c.Param("name"), input.RemoveHome, err == nil)
			if err != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			c.Status(http.StatusNoContent)
			return
		case "password":
			if err := management.SetSystemPassword(c.Request.Context(), c.Param("name"), input.SystemPassword); err != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			c.Status(http.StatusNoContent)
		case "key-challenge":
			if _, err := management.KeyAccount(c.Request.Context(), c.Param("name")); err != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			token := make([]byte, 32)
			_, _ = rand.Read(token)
			challenge := keyChallenge{c.Param("name"), hex.EncodeToString(token), time.Now().Add(5 * time.Minute)}
			challengeLock.Lock()
			for id, existing := range challenges {
				if time.Now().After(existing.expires) {
					delete(challenges, id)
				}
			}
			challenges[user.ID] = challenge
			challengeLock.Unlock()
			c.JSON(http.StatusOK, gin.H{"challenge": challenge.token})
			return
		case "add-key":
			challengeLock.Lock()
			challenge := challenges[user.ID]
			challengeLock.Unlock()
			valid := challenge.account == c.Param("name") && challenge.token == input.Challenge && time.Now().Before(challenge.expires)
			if valid {
				ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
				err := management.VerifyKeyProof(ctx, input.PublicKey, challenge.token, input.Signature)
				cancel()
				if err != nil {
					c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
					return
				}
				challengeLock.Lock()
				valid = challenges[user.ID] == challenge && time.Now().Before(challenge.expires)
				if valid {
					delete(challenges, user.ID)
				}
				challengeLock.Unlock()
			}
			if !valid {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "验证码已失效，请重新生成"})
				return
			}
			keyOperation(c, func(data string) (string, error) { return management.AddKey(data, input.PublicKey) })
		case "remove-key":
			keyOperation(c, func(data string) (string, error) { return management.RemoveKey(data, input.Fingerprint) })
		default:
			c.Status(http.StatusNotFound)
			return
		}
		logging.AppSSH.Info("面板用户 ID %d，目标 %q，操作 %s，状态 %d", user.ID, c.Param("name"), operation, c.Writer.Status())
	})
	group.POST("/policy/:operation", func(c *gin.Context) {
		var input sshChange
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		user := c.MustGet("sshUser").(*auth.User)
		if policy == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 25*time.Second)
		defer cancel()
		var err error
		operation := c.Param("operation")
		switch operation {
		case "apply":
			_, err = policy.Apply(ctx, management.Policy{RootLogin: input.RootLogin, Port: input.Port, PasswordAuth: input.PasswordAuth, PublicKeyAuth: input.PublicKeyAuth})
		case "confirm", "rollback":
			err = policy.Finish(ctx, operation == "confirm")
		default:
			c.Status(http.StatusNotFound)
			return
		}
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		} else {
			c.Status(http.StatusNoContent)
		}
		logging.AppSSH.Info("面板用户 ID %d，SSH 服务操作 %s，状态 %d", user.ID, operation, c.Writer.Status())
	})
}

func keyOperation(c *gin.Context, change func(string) (string, error)) {
	account, err := management.KeyAccount(c.Request.Context(), c.Param("name"))
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	data, err := management.KeyFile(account, change)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, management.ParseKeys(data))
}

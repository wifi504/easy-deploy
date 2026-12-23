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

	SystemPassword string    `json:"systemPassword"`
	PublicKey      string    `json:"publicKey"`
	Fingerprint    string    `json:"fingerprint"`
	Challenge      string    `json:"challenge"`
	Signature      string    `json:"signature"`
	RootLogin      string    `json:"rootLogin"`
	Port           int       `json:"port"`
	TrialDeadline  time.Time `json:"trialDeadline"`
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
	group := api.Group("/ssh", requirePanelUser(store))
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
	group.GET("/users", func(c *gin.Context) {
		page, pageSize, offset, ok := managementPage(c)
		if !ok {
			return
		}
		users, total, err := management.ListSSHAccounts(c.Request.Context(), pageSize, offset)
		if err != nil {
			authError(c, err)
			return
		}
		writeManagementPage(c, page, pageSize, total, users)
	})
	group.POST("/users", func(c *gin.Context) {
		var input management.NewAccount
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		finishAudit, ok := beginHostAudit(c, store, auth.AuditSystemUser, input.Name, "system-user-create", "新增系统用户")
		if !ok {
			return
		}
		defer finishAudit()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 30*time.Second)
		defer cancel()
		actor := c.MustGet("panelUser").(*auth.User)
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
		user := c.MustGet("panelUser").(*auth.User)
		if action, detail := sshAccountAudit(operation, input); action != "" {
			finishAudit, ok := beginHostAudit(c, store, auth.AuditSystemUser, c.Param("name"), action, detail)
			if !ok {
				return
			}
			defer finishAudit()
		}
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
		user := c.MustGet("panelUser").(*auth.User)
		if policy == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 25*time.Second)
		defer cancel()
		operation := c.Param("operation")
		if operation == "apply" && c.Query("background") == "true" {
			queueConfigurationTrial(c, store, "apply-trial-ssh", "SSH 试用变更",
				management.Policy{RootLogin: input.RootLogin, Port: input.Port, PasswordAuth: input.PasswordAuth, PublicKeyAuth: input.PublicKeyAuth})
			return
		}
		var detail string
		switch operation {
		case "apply":
			detail = sshPolicyDetail(input)
		case "confirm":
			detail = "确认并保留 SSH 配置"
		case "rollback":
			detail = "手动回退 SSH 配置"
		default:
			c.Status(http.StatusNotFound)
			return
		}
		finishAudit, ok := beginHostAudit(c, store, auth.AuditSSHConfig, "OpenSSH", "ssh-policy-"+operation, detail)
		if !ok {
			return
		}
		defer finishAudit()
		var err error
		var deadline time.Time
		var kept bool
		switch operation {
		case "apply":
			deadline, err = policy.Apply(ctx, management.Policy{RootLogin: input.RootLogin, Port: input.Port, PasswordAuth: input.PasswordAuth, PublicKeyAuth: input.PublicKeyAuth})
		case "confirm", "rollback":
			deadline, kept, err = policy.FinishTrial(ctx, operation == "confirm", input.TrialDeadline)
		}
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		} else {
			taskCtx, stopTask := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stopTask()
			var taskErr error
			if operation == "apply" {
				taskErr = store.RecordTrialTask(taskCtx, user.ID, auth.SSHTrialTaskID(deadline), "ssh-trial", "SSH 试用变更", deadline)
			} else if kept {
				taskErr = store.ResolveTrialTask(taskCtx, auth.SSHTrialTaskID(deadline), "succeeded", "已确认保留 SSH 配置")
			} else {
				taskErr = store.ResolveTrialTask(taskCtx, auth.SSHTrialTaskID(deadline), "cancelled", "已回退 SSH 配置")
			}
			if taskErr != nil {
				logging.AppSSH.Error("更新 SSH 试用任务失败：%v", taskErr)
			}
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

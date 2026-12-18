package management

import (
	"context"
	"os"
	"strings"
	"time"
)

func inspectAccountCredentials(ctx context.Context, sshd string, accounts []Account) {
	passwords := make(map[string]string)
	if data, err := os.ReadFile("/etc/shadow"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			name, fields, found := strings.Cut(line, ":")
			if found {
				hash, _, _ := strings.Cut(fields, ":")
				passwords[name] = passwordStatus(hash)
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for i := range accounts {
		accounts[i].PasswordStatus = passwords[accounts[i].Name]
		if accounts[i].PasswordStatus == "" {
			accounts[i].PasswordStatus = "unknown"
		}
		accounts[i].PublicKeyStatus = inspectPublicKeys(ctx, sshd, accounts[i])
	}
}

func passwordStatus(value string) string {
	hash := strings.TrimLeft(value, "!")
	if hash == "" || strings.HasPrefix(hash, "*") {
		return "unset"
	}
	if hash != value {
		return "locked"
	}
	return "set"
}

func inspectPublicKeys(ctx context.Context, sshd string, account Account) string {
	config, err := sshConfig(ctx, sshd, account.Name)
	if err != nil {
		return "unknown"
	}
	known := true
	for _, setting := range []string{"authorizedkeyscommand", "trustedusercakeys"} {
		if value := first(config[setting]); value != "" && value != "none" {
			known = false
		}
	}
	files := strings.Fields(first(config["authorizedkeysfile"]))
	if len(files) == 0 {
		return "unknown"
	}
	for _, file := range files {
		path := strings.TrimPrefix(strings.TrimPrefix(file, account.Home+"/"), "%h/")
		switch path {
		case "none":
			// 此项表示关闭文件来源。
		case ".ssh/authorized_keys", ".ssh/authorized_keys2":
			data, err := accountKeyFile(account, strings.TrimPrefix(path, ".ssh/"), nil)
			if err != nil {
				known = false
			} else if len(ParseKeys(data)) != 0 {
				return "set"
			}
		default:
			known = false
		}
	}
	if known {
		return "unset"
	}
	return "unknown"
}

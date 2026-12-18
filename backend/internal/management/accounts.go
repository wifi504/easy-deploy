package management

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type NewAccount struct {
	Name string `json:"name"`
}

type DeleteAccountRequest struct {
	NameConfirmation string `json:"nameConfirmation"`
	UID              *int   `json:"uid"`
	Home             string `json:"home"`
	RemoveHome       bool   `json:"removeHome"`
}

type SudoAccountRequest struct {
	UID     *int  `json:"uid"`
	Enabled *bool `json:"enabled"`
}

func inspectSudo(accounts []Account) {
	for i := range accounts {
		accounts[i].SudoEnabled = accounts[i].UID == 0
	}
	if _, err := os.Stat("/usr/bin/sudo"); err != nil {
		return
	}
	data, err := os.ReadFile("/etc/group")
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		row := strings.Split(line, ":")
		if len(row) != 4 || row[0] != "sudo" {
			continue
		}
		gid, err := strconv.Atoi(row[2])
		if err != nil || gid <= 0 {
			return
		}
		members := strings.Split(row[3], ",")
		for i := range accounts {
			account := &accounts[i]
			if account.UID != 0 {
				account.SudoEnabled = account.GID == gid || slices.Contains(members, account.Name)
				account.SudoEditable = account.GID != gid
			}
		}
		return
	}
}

var newLoginName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

func validateNewAccount(input NewAccount) error {
	if !newLoginName.MatchString(input.Name) || input.Name == "root" {
		return errors.New("用户名须以小写字母或下划线开头，最多 32 个字符")
	}
	return nil
}

func validateDeleteTarget(account Account, request DeleteAccountRequest) error {
	if account.UID == 0 || account.Name == "root" {
		return errors.New("禁止删除 root 或其他 UID 0 账号")
	}
	if request.NameConfirmation != account.Name {
		return errors.New("请输入完整用户名确认删除")
	}
	if request.UID == nil || *request.UID != account.UID || request.Home != account.Home {
		return errors.New("用户信息已变化，请刷新并重新确认")
	}
	return nil
}

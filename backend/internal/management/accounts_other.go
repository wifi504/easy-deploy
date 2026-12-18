//go:build !linux

package management

import (
	"context"
	"errors"
)

func CreateAccount(context.Context, NewAccount) (Account, error) {
	return Account{}, errors.New("本机账号管理仅支持 Linux")
}

func DeleteAccount(context.Context, string, DeleteAccountRequest) error {
	return errors.New("本机账号管理仅支持 Linux")
}

func SetAccountSudo(context.Context, string, SudoAccountRequest) error {
	return errors.New("本机账号管理仅支持 Linux")
}

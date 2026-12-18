//go:build !linux

package management

import "errors"

func KeyFile(Account, func(string) (string, error)) (string, error) {
	return "", errors.New("公钥管理只支持 Linux")
}

func accountKeyFile(Account, string, func(string) (string, error)) (string, error) {
	return "", errors.New("公钥管理只支持 Linux")
}

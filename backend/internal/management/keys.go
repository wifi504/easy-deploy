package management

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

const managedComment = "easy-deploy"

type PublicKey struct {
	Fingerprint string `json:"fingerprint"`
	Algorithm   string `json:"algorithm"`
	Comment     string `json:"comment"`
	Managed     bool   `json:"managed"`
}

func KeyAccount(ctx context.Context, name string) (Account, error) {
	account, err := lookupAccount(name)
	if err != nil {
		return Account{}, err
	}
	sshd, err := findSSHD()
	if err != nil {
		return Account{}, err
	}
	config, err := sshConfig(ctx, sshd, name)
	if err != nil {
		return Account{}, err
	}
	files := strings.Fields(first(config["authorizedkeysfile"]))
	for _, file := range files {
		switch file {
		case ".ssh/authorized_keys", "%h/.ssh/authorized_keys":
			return account, nil
		}
	}
	return Account{}, errors.New("此用户使用自定义授权公钥路径，请在主机上管理")
}

func ParseKeys(data string) []PublicKey {
	keys := make([]PublicKey, 0)
	for _, line := range strings.Split(data, "\n") {
		key, ok := parseKey(line)
		if ok {
			keys = append(keys, key)
		}
	}
	return keys
}

func parseKey(line string) (PublicKey, bool) {
	key, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return PublicKey{}, false
	}
	return PublicKey{Fingerprint: ssh.FingerprintSHA256(key), Algorithm: key.Type(), Comment: comment,
		Managed: len(options) == 0 && comment == managedComment}, true
}

func parseNewKey(input string) (ssh.PublicKey, error) {
	input = strings.TrimSpace(input)
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(input))
	if err != nil || strings.ContainsAny(input, "\r\n") || len(rest) != 0 || len(options) != 0 {
		return nil, errors.New("请输入一行 OpenSSH 公钥，不含授权选项")
	}
	switch key.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSA,
		ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256:
	default:
		return nil, errors.New("不支持该公钥算法")
	}
	return key, nil
}

func AddKey(data, input string) (string, error) {
	key, err := parseNewKey(input)
	if err != nil {
		return "", err
	}
	fingerprint := ssh.FingerprintSHA256(key)
	for _, existing := range ParseKeys(data) {
		if existing.Fingerprint == fingerprint {
			return "", errors.New("该公钥已存在")
		}
	}
	if data != "" && !strings.HasSuffix(data, "\n") {
		data += "\n"
	}
	return data + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " " + managedComment + "\n", nil
}

func RemoveKey(data, fingerprint string) (string, error) {
	var remaining strings.Builder
	found := false
	for _, line := range strings.SplitAfter(data, "\n") {
		if key, ok := parseKey(line); ok && key.Fingerprint == fingerprint {
			found = true
			continue
		}
		remaining.WriteString(line)
	}
	if !found {
		return "", errors.New("找不到该授权公钥")
	}
	return remaining.String(), nil
}

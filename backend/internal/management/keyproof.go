package management

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

func VerifyKeyProof(ctx context.Context, input, challenge, signature string) error {
	key, err := parseNewKey(input)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "easy-deploy-key-proof-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	allowed := filepath.Join(dir, "allowed_signers")
	proof := filepath.Join(dir, "signature")
	if err := os.WriteFile(allowed, append([]byte("easy-deploy "), ssh.MarshalAuthorizedKey(key)...), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(proof, []byte(strings.TrimSpace(signature)+"\n"), 0600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-Y", "verify", "-f", allowed, "-I", "easy-deploy", "-n", "easy-deploy", "-s", proof)
	cmd.Stdin = strings.NewReader(challenge)
	if err := cmd.Run(); errors.Is(err, exec.ErrNotFound) {
		return errors.New("服务器缺少 ssh-keygen，无法验证签名")
	} else if err != nil {
		return errors.New("签名验证失败，请使用与公钥配对的私钥签署当前验证码")
	}
	return nil
}

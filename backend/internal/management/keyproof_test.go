package management

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyKeyProof(t *testing.T) {
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("本机缺少 ssh-keygen")
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command(keygen, "-q", "-t", "rsa", "-b", "4096", "-N", "", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("生成测试密钥：%v：%s", err, out)
	}
	publicKey, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	const challenge = "easy-deploy-test-challenge"
	cmd := exec.Command(keygen, "-Y", "sign", "-n", "easy-deploy", "-f", keyPath)
	cmd.Stdin = strings.NewReader(challenge)
	signature, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyKeyProof(context.Background(), string(publicKey), challenge, string(signature)); err != nil {
		t.Fatal(err)
	}
	if err := VerifyKeyProof(context.Background(), string(publicKey), challenge+"-other", string(signature)); err == nil {
		t.Fatal("其他验证码的签名应被拒绝")
	}
}

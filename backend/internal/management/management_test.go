package management

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestFilterAccounts(t *testing.T) {
	const passwd = `root:x:0:0:root:/root:/bin/bash
sync:x:4:65534:sync:/bin:/bin/sync
svc:x:999:999:service:/srv/svc:/bin/bash
operator:x:1000:1000:operator:/home/operator:/bin/bash
batch:x:1001:1001:batch:/home/batch:/usr/sbin/nologin
halt:x:1002:1002:halt:/home/halt:/sbin/halt
alternate:x:0:0:alternate:/root:/bin/bash`
	const shells = "/bin/bash\n/usr/sbin/nologin\n/sbin/halt\n"
	accounts := filterAccounts(passwd, shells, "UID_MIN 1000\nUID_MAX 2000")
	if len(accounts) != 2 || accounts[0].Name != "root" || accounts[1].Name != "operator" {
		t.Fatalf("可管理的登录账号有误：%+v", accounts)
	}
}

func TestAccountMutationValidation(t *testing.T) {
	if err := validateNewAccount(NewAccount{Name: "operator"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"root", "--root", ""} {
		if err := validateNewAccount(NewAccount{Name: name}); err == nil {
			t.Fatalf("非法用户名通过校验：%q", name)
		}
	}
	uid := 1000
	current := Account{Name: "operator", UID: uid, Home: "/home/operator"}
	request := DeleteAccountRequest{NameConfirmation: current.Name, UID: &uid, Home: current.Home}
	if err := validateDeleteTarget(current, request); err != nil {
		t.Fatal(err)
	}
	if err := validateDeleteTarget(Account{Name: "root", UID: 0, Home: "/root"}, request); err == nil {
		t.Fatal("root 必须受保护")
	}
	current.UID++
	if err := validateDeleteTarget(current, request); err == nil {
		t.Fatal("UID 变化后必须重新确认")
	}
}

func TestPasswordStatus(t *testing.T) {
	for value, want := range map[string]string{
		"": "unset", "!": "unset", "!!": "unset", "*": "unset",
		"$y$example": "set", "!$y$example": "locked",
	} {
		if got := passwordStatus(value); got != want {
			t.Fatalf("密码状态 = %q，期望 %q", got, want)
		}
	}
}

func TestSocketPortOverride(t *testing.T) {
	hosts, ports, err := socketEndpoints("0.0.0.0:22 (Stream) [::]:22 (Stream)")
	if err != nil || len(ports) != 1 || ports[0] != "22" {
		t.Fatalf("无法识别实际监听端口：%v %v", ports, err)
	}
	want := socketMarker + "[Socket]\nListenStream=\nListenStream=0.0.0.0:2222\nListenStream=2222\n"
	if got := string(renderSocketPort(hosts, "2222")); got != want {
		t.Fatalf("Socket 监听覆盖有误：%q", got)
	}
	if _, _, err := socketEndpoints("/run/custom.sock (Stream)"); err == nil {
		t.Fatal("应拒绝非 TCP 监听")
	}
}

func TestIPCertificate(t *testing.T) {
	dir := t.TempDir()
	firstFingerprint, err := PrepareTLS(dir, "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Certificates[0].Leaf.VerifyHostname("192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	cert := cfg.Certificates[0].Leaf
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || key.N.BitLen() != 4096 || cert.SignatureAlgorithm != x509.SHA256WithRSA {
		t.Fatalf("预期 RSA 4096 和 SHA-256 签名，实际为 %T / %v", cert.PublicKey, cert.SignatureAlgorithm)
	}
	if firstFingerprint != fingerprint(cert.Raw) || len(firstFingerprint) != 64 {
		t.Fatal("证书 SHA-256 指纹不一致")
	}
	secondFingerprint, err := PrepareTLS(dir, "192.0.2.10")
	if err != nil || secondFingerprint != firstFingerprint {
		t.Fatalf("证书发生变化：%v", err)
	}
	if _, err := PrepareTLS(dir, "192.0.2.11"); err == nil {
		t.Fatal("证书不匹配时应要求人工处理")
	}
}

func TestAuthorizedKeysPreservesExternalLines(t *testing.T) {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	const external = "# 既有内容\n\n"
	updated, err := AddKey(external, string(ssh.MarshalAuthorizedKey(key)))
	if err != nil {
		t.Fatal(err)
	}
	keys := ParseKeys(updated)
	if len(keys) != 1 || !keys[0].Managed {
		t.Fatalf("公钥记录有误：%#v", keys)
	}
	if _, err := AddKey(updated, string(ssh.MarshalAuthorizedKey(key))); err == nil {
		t.Fatal("重复公钥应被拒绝")
	}
	cleared, err := RemoveKey(updated, keys[0].Fingerprint)
	if err != nil || cleared != external {
		t.Fatalf("既有内容未保留：%q，%v", cleared, err)
	}
}

func TestSSHPolicyPreservesUnmanagedConfig(t *testing.T) {
	const external = "# 原配置\nPasswordAuthentication yes\n"
	patched := renderPolicy([]byte(external), Policy{RootLogin: "prohibit-password", PasswordAuth: "no", PublicKeyAuth: "yes"}, []string{"22", "2222"})
	if !strings.Contains(string(patched), "Port 22\nPort 2222\n") {
		t.Fatal("过渡配置应同时包含旧端口和新端口")
	}
	restored, err := unmanagedConfig(patched)
	if err != nil || string(restored) != external {
		t.Fatalf("既有内容未保留：%q，%v", restored, err)
	}
	if validateConfigTree([]byte("Match User root\n"), 0) == nil {
		t.Fatal("存在 Match 时应拒绝接管")
	}
}

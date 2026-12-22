package hostsettings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMOTDScriptLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "50-custom")
	source := "#!/bin/sh\nprintf 'hello\\n'\n"
	create := Action{Operation: "host-motd-add", Name: "50-custom", Value: source}
	if err := changeMOTDScript(dir, nil, create); err != nil {
		t.Fatal(err)
	}
	raw, mode, err := regularConfig(path)
	if err != nil || mode&0111 != 0 || !isManagedMOTD(string(raw)) {
		t.Fatalf("新脚本应标记为面板创建且默认关闭，权限 %o，错误 %v", mode, err)
	}
	if err := changeMOTDScript(dir, nil, create); err == nil {
		t.Fatal("应拒绝覆盖同名脚本")
	}
	items := []MOTDEntry{{ID: "script:50-custom", Name: "50-custom", path: path, Script: true}}
	blocked := filepath.Join(dir, "60-existing")
	if err := os.WriteFile(blocked, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	change := Action{Operation: "host-motd-edit", ID: items[0].ID, Name: "60-existing", Value: source}
	if err := changeMOTDScript(dir, items, change); err == nil {
		t.Fatal("应拒绝改成已存在的文件名")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("改名冲突不能删除旧脚本", err)
	}
	change.Name = "70-custom"
	if err := changeMOTDScript(dir, items, change); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("改名后旧文件仍存在", err)
	}
	items[0] = MOTDEntry{ID: "script:70-custom", Name: "70-custom", path: filepath.Join(dir, "70-custom"), Script: true}
	if _, newMode, err := regularConfig(items[0].path); err != nil || newMode != mode {
		t.Fatalf("改名须保留原模式：%o，%v", newMode, err)
	}
	if err := changeMOTDScript(dir, items, Action{Operation: "host-motd-delete", ID: items[0].ID}); err != nil {
		t.Fatal(err)
	}
	items[0] = MOTDEntry{ID: "script:60-existing", Name: "60-existing", path: blocked, Script: true}
	if err := changeMOTDScript(dir, items, Action{Operation: "host-motd-delete", ID: items[0].ID}); err == nil {
		t.Fatal("不应删除系统脚本")
	}
}

func TestMOTDOutputLimit(t *testing.T) {
	var out motdOutput
	value := []byte(strings.Repeat("a", maxMOTDOutput+10))
	n, err := out.Write(value)
	if n != len(value) || err != nil || !out.truncated || out.Len() != maxMOTDOutput {
		t.Fatalf("输出截断异常，写入 %d，保留 %d，错误 %v", n, out.Len(), err)
	}
}
func TestReadLinkedMOTDScript(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "package")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	source := "#!/bin/sh\nprintf 'hello\\n'\n"
	target := filepath.Join(root, "wrapper")
	if err := os.WriteFile(target, []byte(source), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "50-landscape-sysinfo")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("环境无法创建符号链接：%v", err)
	}
	if _, mode, _ := regularConfig(target); mode&0111 == 0 {
		t.Skip("环境不支持执行权限")
	}
	if got, err := readLinkedMOTDScript(link, root); err != nil || got != source {
		t.Fatalf("应读到包内脚本源码：%q，%v", got, err)
	}
	if _, err := readLinkedMOTDScript(link, filepath.Join(dir, "other")); err == nil {
		t.Fatal("不应读取许可目录外的目标")
	}
}
func TestMOTDSystemScriptCanBeEditedAndRenamed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "50-system")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho original\n"), 0755); err != nil {
		t.Fatal(err)
	}
	_, mode, err := regularConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	item := MOTDEntry{ID: "script:50-system", Name: "50-system", path: path, Script: true}
	action := Action{ID: item.ID, Operation: "host-motd-edit", Name: "70-system", Value: "#!/bin/sh\necho changed\n"}
	if err := changeMOTDScript(dir, []MOTDEntry{item}, action); err != nil {
		t.Fatal(err)
	}
	changed, modeAfter, err := regularConfig(filepath.Join(dir, "70-system"))
	if err != nil || string(changed) != action.Value || modeAfter != mode {
		t.Fatalf("系统脚本应保留类型和权限：%q %o %v", changed, modeAfter, err)
	}
}

func TestMOTDLinkTogglePreservesTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside")
	path := filepath.Join(dir, "50-system")
	if err := os.WriteFile(target, []byte("fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("环境无法创建符号链接：%v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	item := MOTDEntry{Name: "50-system", path: path, Enabled: true}
	if err := toggleLinkedMOTD(dir, item, false); err != nil {
		t.Fatal(err)
	}
	item.path += motdDisabledSuffix
	item.Enabled = false
	if got, err := os.Readlink(item.path); err != nil || got != target {
		t.Fatalf("停用链接应保留目标：%q，%v", got, err)
	}
	if err := toggleLinkedMOTD(dir, item, true); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(target)
	if err != nil || info.Mode() != after.Mode() {
		t.Fatalf("启停不得改动链接目标：%v", err)
	}
}
func TestConvertStaticMOTDKeepsLiteralTextAndRejectsCollision(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "welcome")
	dest := filepath.Join(dir, "05-welcome")
	text := "Hello 'there' 100% $HOME \\n\n"
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := convertStaticMOTD(path, dir, "05-welcome"); err == nil {
		t.Fatal("转换不应覆盖现有脚本")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != text {
		t.Fatalf("转换失败后原文应保留：%q，%v", data, err)
	}
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	if err := convertStaticMOTD(path, dir, "05-welcome"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	want := "#!/bin/sh\n" + motdMarker + "\ncat <<'MOTD_EOF'\n" + text + "MOTD_EOF\n"
	if err != nil || string(raw) != want {
		t.Fatalf("生成脚本未保留字面文本：%q，%v", raw, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("转换成功后原静态提示应移除：%v", err)
	}
}

func TestStaticMOTDShellChoosesUnusedDelimiter(t *testing.T) {
	value := "  first line\nMOTD_EOF\nMOTD_EOF_\n"
	want := "#!/bin/sh\ncat <<'MOTD_EOF__'\n" + value + "MOTD_EOF__\n"
	if got := staticMOTDShell(value); got != want {
		t.Fatalf("分隔符与正文冲突：%q", got)
	}
}

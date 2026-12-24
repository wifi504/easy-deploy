package hostsettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type BlockDevice struct {
	Name       string        `json:"name"`
	Path       string        `json:"path"`
	Kind       string        `json:"type"`
	Device     string        `json:"maj:min"`
	Bytes      uint64        `json:"size"`
	Start      *json.Number  `json:"start"`
	Filesystem string        `json:"fstype"`
	UUID       string        `json:"uuid"`
	ReadOnly   bool          `json:"ro"`
	Model      string        `json:"model"`
	Serial     string        `json:"serial"`
	Transport  string        `json:"tran"`
	Rotating   *bool         `json:"rota"`
	Table      string        `json:"pttype"`
	Label      string        `json:"label"`
	Partition  string        `json:"partuuid"`
	Children   []BlockDevice `json:"children,omitempty"`
}

type DiskInventory struct {
	Storage
	Devices          []BlockDevice        `json:"devices"`
	PhysicalVolumes  map[string][]string  `json:"physicalVolumes"`
	PhysicalUsage    map[string]DiskGroup `json:"physicalUsage"`
	Groups           map[string]DiskGroup `json:"groups"`
	Automatic        map[string]bool      `json:"automatic"`
	AutomaticTargets map[string][]string  `json:"automaticTargets"`
	DiskError        string               `json:"diskError,omitempty"`
	ConfigError      string               `json:"configError,omitempty"`
}

type DiskGroup struct {
	Extent uint64                `json:"extent,omitempty"`
	Bytes  uint64                `json:"bytes"`
	Free   uint64                `json:"free"`
	RAID   map[string]lvCapacity `json:"raid,omitempty"`
}

type MountChange struct {
	EnableAutomatic bool   `json:"enableAutomatic"`
	ReadOnly        bool   `json:"readOnly"`
	CancelAutomatic bool   `json:"cancelAutomatic"`
	Target          string `json:"target"`
	Device          string `json:"device"`
	Identity        string `json:"identity"`
	Automatic       bool   `json:"automatic"`
	Unmount         bool   `json:"unmount"`
}

const fstabPath = "/etc/fstab"

func (s *Settings) blockDevices(ctx context.Context) ([]BlockDevice, error) {
	raw, err := s.run(ctx, "lsblk", "--json", "--bytes", "--tree", "--output", "NAME,PATH,TYPE,MAJ:MIN,SIZE,START,FSTYPE,UUID,RO,MODEL,SERIAL,TRAN,ROTA,PTTYPE,LABEL,PARTUUID")
	if err != nil {
		return nil, errors.New("无法读取块设备")
	}
	payload := struct {
		Devices []BlockDevice `json:"blockdevices"`
	}{Devices: []BlockDevice{}}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, errors.New("无法解析块设备信息")
	}
	return payload.Devices, nil
}

func (s *Settings) Disks(ctx context.Context) DiskInventory {
	result := DiskInventory{Storage: s.Storage(ctx), Automatic: map[string]bool{}, AutomaticTargets: map[string][]string{}, PhysicalVolumes: map[string][]string{}, PhysicalUsage: map[string]DiskGroup{}, Groups: map[string]DiskGroup{}}
	devices, err := s.blockDevices(ctx)
	result.Devices = devices
	if err != nil {
		result.DiskError = err.Error()
	}
	pvs, _, _ := s.loadLVMRows(ctx, "pvs", "pv", "pv_name,vg_name,pv_size,pv_free,pv_attr")
	for _, pv := range pvs {
		path, group := pv["pv_name"], pv["vg_name"]
		if size := number(pv["pv_size"]); path != "" && size > 0 && pv["pv_free"] != "" {
			result.PhysicalUsage[path] = DiskGroup{Bytes: size, Free: number(pv["pv_free"])}
		}
		if group != "" {
			result.PhysicalVolumes[group] = append(result.PhysicalVolumes[group], path)
		}
	}
	raw, err := s.run(ctx, "vgs", "--reportformat", "json", "--units", "b", "--nosuffix", "-o", "vg_name,vg_size,vg_free,vg_extent_size")
	if err == nil {
		var payload struct {
			Report []struct {
				VG []map[string]string `json:"vg"`
			}
		}
		if json.Unmarshal([]byte(raw), &payload) == nil {
			for _, report := range payload.Report {
				for _, vg := range report.VG {
					name := vg["vg_name"]
					group := DiskGroup{Bytes: number(vg["vg_size"]), Free: number(vg["vg_free"]), Extent: number(vg["vg_extent_size"]), RAID: map[string]lvCapacity{}}
					candidates := raidCandidates(pvs, name)
					for layout := range raidLayouts {
						group.RAID[layout] = raidCapacity(layout, group.Extent, candidates)
					}
					result.Groups[name] = group
				}
			}
		}
	}
	config, _, err := regularConfig(fstabPath)
	if err != nil {
		result.ConfigError = "无法读取开机挂载配置"
	}
	for _, line := range strings.Split(string(config), "\n") {
		fields := fstabFields(line)
		if len(fields) >= 4 && !mountOption(fields[3], "noauto") {
			target := fstabUnescape.Replace(fields[1])
			result.Automatic[target] = true
			if automaticBlockMount(fields) && path.IsAbs(target) {
				if id := configuredDeviceID(result.Devices, fields[0]); id != "" {
					result.AutomaticTargets[id] = append(result.AutomaticTargets[id], target)
				}
			}
		}
	}
	return result
}

func configuredDeviceID(devices []BlockDevice, source string) string {
	for _, device := range devices {
		if sameMountSource(source, device.Path) {
			return device.Device
		}
		if id := configuredDeviceID(device.Children, source); id != "" {
			return id
		}
	}
	return ""
}

func fstabFields(line string) []string {
	if text := strings.TrimSpace(line); strings.HasPrefix(text, "#") {
		return nil
	}
	return strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' })
}

func (s *Settings) DiskMounts(ctx context.Context) ([]Mount, error) {
	mounts, err := s.Mounts(ctx)
	if err != nil {
		return mounts, err
	}
	config, _, err := regularConfig(fstabPath)
	if err != nil {
		return mounts, nil
	}
	return appendPendingMounts(mounts, config), nil
}

func appendPendingMounts(mounts []Mount, config []byte) []Mount {
	targets := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		targets[mount.Path] = true
	}
	for _, line := range strings.Split(string(config), "\n") {
		fields := fstabFields(line)
		if !automaticBlockMount(fields) {
			continue
		}
		target := fstabUnescape.Replace(fields[1])
		if !path.IsAbs(target) || targets[target] {
			continue
		}
		targets[target] = true
		_, indexErr := fstabEntry(config, target)
		mounts = append(mounts, Mount{
			Path: target, Source: fstabUnescape.Replace(fields[0]), Type: fields[2], Options: fields[3],
			Pending: true, CanCancelAutomatic: validMountTarget(target) && indexErr == nil,
		})
	}
	return mounts
}

func automaticBlockMount(fields []string) bool {
	if len(fields) < 4 || mountOption(fields[3], "noauto") || mountOption(fields[3], "x-systemd.automount") {
		return false
	}
	source := fields[0]
	return strings.HasPrefix(source, "/dev/") || strings.HasPrefix(source, "UUID=") ||
		strings.HasPrefix(source, "LABEL=") || strings.HasPrefix(source, "PARTUUID=") || strings.HasPrefix(source, "PARTLABEL=")
}

func mountOption(options, option string) bool {
	return strings.Contains(","+options+",", ","+option+",")
}

var (
	fstabUnescape  = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\134`, `\`)
	fstabEscape    = strings.NewReplacer(`\`, `\134`, " ", `\040`, "\t", `\011`)
	filesystemUUID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,127}$`)
)

func fstabEntry(data []byte, target string) (int, error) {
	index := -1
	for i, line := range strings.Split(string(data), "\n") {
		fields := fstabFields(line)
		if len(fields) >= 2 && fstabUnescape.Replace(fields[1]) == target {
			if index >= 0 || len(fields) < 4 {
				return -1, errors.New("目标目录有重复或无效的开机挂载配置")
			}
			index = i
		}
	}
	return index, nil
}

func withinPath(parent, child string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

func validMountTarget(target string) bool {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target || target == "/" || strings.ContainsAny(target, "\x00\r\n") {
		return false
	}
	for _, system := range []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/proc", "/run", "/sbin", "/sys", "/usr", "/var", "/tmp", "/home", "/root", "/opt"} {
		if target == system || (withinPath(system, target) && system != "/var" && system != "/home" && system != "/root" && system != "/opt" && system != "/tmp") {
			return false
		}
	}
	for _, system := range []string{"/var/lib", "/var/log", "/var/cache", "/var/spool", "/var/run", "/var/lock"} {
		if withinPath(system, target) {
			return false
		}
	}
	return !strings.Contains(target+"/", "/.easy-deploy/")
}

func mountType(kind string) string {
	switch kind {
	case "ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs", "vfat", "exfat":
		return kind
	case "ntfs", "ntfs3":
		return "ntfs3"
	default:
		return ""
	}
}

type activeMount struct {
	Target     string
	Source     string
	Device     string `json:"maj:min"`
	Filesystem string `json:"fstype"`
	Options    string `json:"options"`
}

func (s *Settings) currentMounts(ctx context.Context) ([]activeMount, error) {
	raw, err := s.run(ctx, "findmnt", "--kernel", "--json", "--list", "--output", "TARGET,SOURCE,MAJ:MIN,FSTYPE,OPTIONS")
	if err != nil {
		return nil, errors.New("无法核对当前挂载")
	}
	var table struct{ Filesystems []activeMount }
	if err := json.Unmarshal([]byte(raw), &table); err != nil || table.Filesystems == nil {
		return nil, errors.New("无法解析当前挂载")
	}
	return table.Filesystems, nil
}

func sameMountSource(configured, mounted string) bool {
	configured = fstabUnescape.Replace(configured)
	mounted, _, _ = strings.Cut(mounted, "[")
	for tag, dir := range map[string]string{"UUID=": "by-uuid", "LABEL=": "by-label", "PARTUUID=": "by-partuuid", "PARTLABEL=": "by-partlabel"} {
		if value, ok := strings.CutPrefix(configured, tag); ok {
			if !filepath.IsLocal(value) || strings.Contains(value, "/") {
				return false
			}
			configured = filepath.Join("/dev/disk", dir, value)
			break
		}
	}
	if !strings.HasPrefix(configured, "/dev/") {
		return false
	}
	if configured == mounted {
		return true
	}
	a, errA := os.Stat(configured)
	b, errB := os.Stat(mounted)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func findBlock(devices []BlockDevice, name string) (BlockDevice, bool) {
	for _, device := range devices {
		if device.Path == name {
			return device, true
		}
		if found, ok := findBlock(device.Children, name); ok {
			return found, true
		}
	}
	return BlockDevice{}, false
}

func uniqueFilesystemUUID(devices []BlockDevice, uuid string) bool {
	if !filesystemUUID.MatchString(uuid) {
		return false
	}
	matched := map[string]bool{}
	var collect func([]BlockDevice)
	collect = func(nodes []BlockDevice) {
		for _, device := range nodes {
			if strings.EqualFold(device.UUID, uuid) {
				matched[device.Device] = true
			}
			collect(device.Children)
		}
	}
	collect(devices)
	return len(matched) == 1
}

func (s *Settings) mountCommand(ctx context.Context, name string, args ...string) error {
	if _, err := s.run(ctx, name, args...); err != nil {
		var commandErr *exec.ExitError
		if errors.As(err, &commandErr) && len(commandErr.Stderr) != 0 {
			return errors.New(strings.TrimSpace(string(commandErr.Stderr)))
		}
		return fmt.Errorf("%s 失败：%w", name, err)
	}
	return nil
}

func (s *Settings) ChangeMount(ctx context.Context, change MountChange) (Outcome, error) {
	if !s.mu.TryLock() {
		return Outcome{}, errors.New("另一项系统设置正在变更")
	}
	defer s.mu.Unlock()
	target := change.Target
	if change.CancelAutomatic {
		return Outcome{}, s.cancelAutomaticMount(ctx, change)
	}
	if change.EnableAutomatic {
		return Outcome{}, s.enableAutomaticMount(ctx, change)
	}
	if resolved, err := filepath.EvalSymlinks(target); err != nil || resolved != target || !validMountTarget(target) {
		return Outcome{}, errors.New("请选择已存在的普通目录，或换用非系统目录")
	}
	active, err := s.currentMounts(ctx)
	if err != nil {
		return Outcome{}, err
	}
	var mounted *activeMount
	for i := range active {
		item := &active[i]
		if item.Target == target {
			if mounted != nil {
				return Outcome{}, errors.New("该目录存在多层挂载，无法安全操作")
			}
			mounted = item
		} else if withinPath(target, item.Target) {
			return Outcome{}, errors.New("目标目录中有其他挂载点")
		}
	}
	var config []byte
	var mode os.FileMode
	index := -1
	if change.Automatic {
		config, mode, err = regularConfig(fstabPath)
		if err != nil {
			return Outcome{}, err
		}
		index, err = fstabEntry(config, target)
		if err != nil {
			return Outcome{}, err
		}
	}
	var nextConfig []byte
	if change.Unmount {
		if mounted == nil || mounted.Device != change.Identity || mounted.Source != change.Device || !strings.HasPrefix(mounted.Source, "/dev/") || mountType(mounted.Filesystem) == "" {
			return Outcome{}, errors.New("目标挂载已变化或不支持卸载，请刷新后重试")
		}
		if change.Automatic && index >= 0 {
			lines := strings.Split(string(config), "\n")
			if !sameMountSource(fstabFields(lines[index])[0], mounted.Source) {
				return Outcome{}, errors.New("开机挂载配置对应其他设备，无法移除")
			}
			nextConfig = []byte(strings.Join(append(lines[:index], lines[index+1:]...), "\n"))
		}
		if err := s.mountCommand(ctx, "umount", "--internal-only", "--", target); err != nil {
			return Outcome{}, err
		}
	} else {
		if mounted != nil {
			return Outcome{}, errors.New("目标目录已有挂载")
		}
		dir, err := os.Open(target)
		if err != nil {
			return Outcome{}, err
		}
		_, err = dir.Readdirnames(1)
		dir.Close()
		if !errors.Is(err, io.EOF) {
			return Outcome{}, errors.New("挂载目录必须为空")
		}
		devices, err := s.blockDevices(ctx)
		if err != nil {
			return Outcome{}, err
		}
		device, ok := findBlock(devices, change.Device)
		fs := mountType(device.Filesystem)
		if !ok || device.Device != change.Identity || fs == "" || !strings.HasPrefix(device.Path, "/dev/") {
			return Outcome{}, errors.New("设备已变化或不支持该文件系统，请刷新后重试")
		}
		for _, item := range active {
			if item.Device == device.Device || sameMountSource(device.Path, item.Source) {
				return Outcome{}, errors.New("这个设备已挂载")
			}
		}
		options := "nosuid,nodev"
		if device.ReadOnly || change.ReadOnly {
			options += ",ro"
		}
		if change.Automatic {
			if index >= 0 || !uniqueFilesystemUUID(devices, device.UUID) {
				return Outcome{}, errors.New("目标已有开机配置，或设备没有唯一有效的文件系统 UUID")
			}
			nextConfig = []byte(strings.TrimSuffix(string(config), "\n") + "\n" +
				fmt.Sprintf("UUID=%s\t%s\t%s\t%s,nofail\t0\t0\n", device.UUID, fstabEscape.Replace(target), fs, options))
		}
		if err := s.mountCommand(ctx, "mount", "--internal-only", "--options-source", "disable", "--types", fs, "--options", options, "--", device.Path, target); err != nil {
			return Outcome{}, err
		}
	}
	if nextConfig != nil {
		latest, _, err := regularConfig(fstabPath)
		if err != nil || !bytes.Equal(latest, config) {
			return Outcome{Partial: true}, errors.New("当前挂载状态已更新，但开机挂载配置已变化，未写入")
		}
		if err := replaceConfig(fstabPath, nextConfig, mode); err != nil {
			return Outcome{Partial: true}, errors.New("当前挂载状态已更新，但无法保存开机挂载配置")
		}
	}
	return Outcome{}, nil
}

func (s *Settings) cancelAutomaticMount(ctx context.Context, change MountChange) error {
	if !validMountTarget(change.Target) {
		return errors.New("该目录不支持取消开机自动挂载")
	}
	config, mode, err := regularConfig(fstabPath)
	if err != nil {
		return err
	}
	index, err := fstabEntry(config, change.Target)
	if err != nil {
		return err
	}
	lines := strings.Split(string(config), "\n")
	if index < 0 {
		return errors.New("开机挂载配置已变化，请刷新后重试")
	}
	fields := fstabFields(lines[index])
	matches := fstabUnescape.Replace(fields[0]) == change.Device
	if change.Identity != "" {
		matches = sameMountSource(fields[0], change.Device)
	}
	if !automaticBlockMount(fields) || !matches {
		return errors.New("开机挂载配置已变化，请刷新后重试")
	}
	active, err := s.currentMounts(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, mount := range active {
		if mount.Target == change.Target {
			if found || change.Identity == "" || mount.Device != change.Identity || mount.Source != change.Device {
				return errors.New("当前挂载已变化，请刷新后重试")
			}
			found = true
		}
	}
	if change.Identity != "" && !found {
		return errors.New("当前挂载已变化，请刷新后重试")
	}
	latest, _, err := regularConfig(fstabPath)
	if err != nil || !bytes.Equal(latest, config) {
		return errors.New("开机挂载配置已变化，请刷新后重试")
	}
	return replaceConfig(fstabPath, []byte(strings.Join(append(lines[:index], lines[index+1:]...), "\n")), mode)
}

func (s *Settings) enableAutomaticMount(ctx context.Context, change MountChange) error {
	if !validMountTarget(change.Target) || !strings.HasPrefix(change.Device, "/dev/") || strings.Contains(change.Device, "[") || change.Identity == "" {
		return errors.New("该挂载不支持设置开机自动挂载")
	}
	config, mode, err := regularConfig(fstabPath)
	if err != nil {
		return err
	}
	if index, err := fstabEntry(config, change.Target); err != nil || index >= 0 {
		return errors.New("该目录已有挂载配置，请刷新后重试")
	}
	active, err := s.currentMounts(ctx)
	if err != nil {
		return err
	}
	var mounted *activeMount
	for i := range active {
		item := &active[i]
		if item.Target == change.Target {
			if mounted != nil || item.Source != change.Device || item.Device != change.Identity || mountType(item.Filesystem) == "" {
				return errors.New("当前挂载已变化或不受支持")
			}
			mounted = item
		}
	}
	if mounted == nil {
		return errors.New("当前挂载已变化，请刷新后重试")
	}
	devices, err := s.blockDevices(ctx)
	if err != nil {
		return err
	}
	device, ok := findBlockByID(devices, change.Identity)
	if !ok || !sameMountSource(device.Path, mounted.Source) || !uniqueFilesystemUUID(devices, device.UUID) {
		return errors.New("设备已变化或没有唯一有效的文件系统 UUID")
	}
	options := "nosuid,nodev"
	if device.ReadOnly || mountOption(mounted.Options, "ro") {
		options += ",ro"
	}
	if mountOption(mounted.Options, "noexec") {
		options += ",noexec"
	}
	latest, _, err := regularConfig(fstabPath)
	if err != nil || !bytes.Equal(latest, config) {
		return errors.New("开机挂载配置已变化，请刷新后重试")
	}
	next := strings.TrimSuffix(string(config), "\n") + "\n" +
		fmt.Sprintf("UUID=%s\t%s\t%s\t%s,nofail\t0\t0\n", device.UUID, fstabEscape.Replace(change.Target), mountType(mounted.Filesystem), options)
	return replaceConfig(fstabPath, []byte(next), mode)
}

func findBlockByID(devices []BlockDevice, id string) (BlockDevice, bool) {
	for _, device := range devices {
		if device.Device == id {
			return device, true
		}
		if match, ok := findBlockByID(device.Children, id); ok {
			return match, true
		}
	}
	return BlockDevice{}, false
}

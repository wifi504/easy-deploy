package hostsettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const diskMiB = uint64(1 << 20)

type DiskAction struct {
	Operation  string `json:"operation"`
	Device     string `json:"device"`
	Identity   string `json:"identity"`
	Group      string `json:"group"`
	Name       string `json:"name"`
	Layout     string `json:"layout"`
	SizeMiB    uint64 `json:"sizeMiB"`
	UseAllFree bool   `json:"useAllFree"`
	StartBytes uint64 `json:"startBytes"`
	Filesystem string `json:"filesystem"`
	Token      string `json:"token"`
}

type DiskPlan struct {
	Token       string   `json:"token"`
	Target      string   `json:"target"`
	Before      uint64   `json:"before"`
	After       uint64   `json:"after"`
	Destructive bool     `json:"destructive"`
	Members     []string `json:"members,omitempty"`
	steps       []diskStep
	snapshot    string
}

type diskStep struct {
	tool       string
	args       []string
	input      string
	verifySize uint64
}

func step(tool string, args ...string) diskStep { return diskStep{tool: tool, args: args} }

type partitionTable struct {
	Label      string
	Sector     uint64 `json:"sectorsize"`
	First      uint64 `json:"firstlba"`
	Last       uint64 `json:"lastlba"`
	Partitions []struct {
		Node  string
		Start uint64
		Size  uint64
		Type  string
	}
}

func (s *Settings) partitionTable(ctx context.Context, disk BlockDevice) (partitionTable, string, error) {
	raw, err := s.run(ctx, "sfdisk", "--json", "--", disk.Path)
	var result struct {
		Table partitionTable `json:"partitiontable"`
	}
	if err != nil || json.Unmarshal([]byte(raw), &result) != nil || result.Table.Sector == 0 {
		return partitionTable{}, "", errors.New("无法读取分区表")
	}
	if result.Table.Label != "gpt" && result.Table.Label != "dos" {
		return partitionTable{}, "", errors.New("仅支持操作 GPT 和 MBR 数据磁盘")
	}
	if result.Table.Last == 0 && disk.Bytes >= result.Table.Sector {
		result.Table.Last = disk.Bytes/result.Table.Sector - 1
	}
	return result.Table, raw, nil
}

func (s *Settings) signatures(ctx context.Context, path string) ([]string, error) {
	raw, err := s.run(ctx, "wipefs", "--json", "--output", "TYPE", "--", path)
	var report struct{ Signatures []struct{ Type string } }
	if err != nil || json.Unmarshal([]byte(raw), &report) != nil {
		return nil, errors.New("无法核对设备上的文件系统或分区表")
	}
	var types []string
	for _, sig := range report.Signatures {
		types = append(types, sig.Type)
	}
	return types, nil
}

func (s *Settings) offlineDevices(ctx context.Context) (func(BlockDevice) error, error) {
	mounts, err := s.currentMounts(ctx)
	if err != nil {
		return nil, err
	}
	swaps, err := os.ReadFile("/proc/swaps")
	if err != nil {
		return nil, errors.New("无法核对交换设备")
	}
	config, _, err := regularConfig(fstabPath)
	if err != nil {
		return nil, err
	}
	crypttab, _, err := regularConfig("/etc/crypttab")
	if err != nil {
		return nil, err
	}
	return func(device BlockDevice) error {
		if device.ReadOnly || !strings.HasPrefix(device.Path, "/dev/") {
			return errors.New("设备只读或不可操作")
		}
		for _, mount := range mounts {
			if mount.Device == device.Device || sameMountSource(device.Path, mount.Source) {
				return fmt.Errorf("%s 已挂载，须先卸载", device.Path)
			}
		}
		for _, line := range strings.Split(string(swaps), "\n") {
			if f := strings.Fields(line); len(f) > 0 && sameMountSource(f[0], device.Path) {
				return errors.New("设备正在用作交换空间")
			}
		}
		for _, line := range strings.Split(string(config), "\n") {
			if f := fstabFields(line); len(f) >= 2 && sameMountSource(f[0], device.Path) {
				return errors.New("设备仍被开机挂载配置引用")
			}
		}
		for _, line := range strings.Split(string(crypttab), "\n") {
			if f := fstabFields(line); len(f) >= 2 && sameMountSource(f[1], device.Path) {
				return errors.New("设备被系统加密卷配置引用")
			}
		}
		return nil
	}, nil
}

func allocatedDisk(devices []BlockDevice, path string) (BlockDevice, bool) {
	for _, disk := range devices {
		if disk.Kind != "disk" {
			continue
		}
		if _, ok := findBlock(disk.Children, path); ok || disk.Path == path {
			return disk, true
		}
	}
	return BlockDevice{}, false
}

func offlineTree(device BlockDevice, check func(BlockDevice) error) error {
	if err := check(device); err != nil {
		return err
	}
	for _, child := range device.Children {
		if child.Kind != "part" {
			return errors.New("磁盘含有 LVM、加密或其他活动映射")
		}
		if err := offlineTree(child, check); err != nil {
			return err
		}
	}
	return nil
}

func (s *Settings) PlanDiskAction(ctx context.Context, request DiskAction) (DiskPlan, error) {
	devices, err := s.blockDevices(ctx)
	if err != nil {
		return DiskPlan{}, err
	}
	var plan DiskPlan
	if request.Operation == "lv-grow-online" || request.Operation == "lv-grow-filesystem" {
		plan, err = s.planOnlineLVMGrowth(ctx, request, devices)
	} else {
		var offline func(BlockDevice) error
		offline, err = s.offlineDevices(ctx)
		if err == nil {
			plan, err = s.prepareDiskAction(ctx, request, devices, offline)
		}
	}
	if err != nil {
		return DiskPlan{}, err
	}
	request.Token = ""
	raw, err := json.Marshal(struct {
		Request       DiskAction
		Devices       []BlockDevice
		Snapshot      string
		Before, After uint64
	}{request, devices, plan.snapshot, plan.Before, plan.After})
	if err != nil {
		return DiskPlan{}, err
	}
	sum := sha256.Sum256(raw)
	plan.Token = hex.EncodeToString(sum[:])
	return plan, nil
}

func (s *Settings) ApplyDiskAction(ctx context.Context, request DiskAction) (Outcome, error) {
	if !s.mu.TryLock() {
		return Outcome{}, errors.New("另一项系统设置正在变更")
	}
	defer s.mu.Unlock()
	plan, err := s.PlanDiskAction(ctx, request)
	if err != nil {
		return Outcome{}, err
	}
	if plan.Token != request.Token {
		return Outcome{}, errors.New("设备或计划已变化，请重新预检")
	}
	if len(plan.steps) == 0 {
		return Outcome{}, errors.New("没有需要执行的磁盘操作")
	}
	for index, operation := range plan.steps {
		raw, err := runHostCommand(ctx, operation.input, operation.tool, operation.args...)
		if err == nil && operation.verifySize != 0 {
			switch operation.tool {
			case "blockdev":
				if number(raw) != operation.verifySize {
					err = errors.New("内核未确认新的分区容量")
				}
			case "dumpe2fs":
				if !ext4Fits(raw, operation.verifySize) {
					err = errors.New("无法确认文件系统已缩小到目标容量")
				}
			}
		}
		if err == nil {
			continue
		}
		var exit *exec.ExitError
		if operation.tool == "e2fsck" && errors.As(err, &exit) && exit.ExitCode() == 1 {
			continue
		}
		detail := err.Error()
		if errors.As(err, &exit) && len(exit.Stderr) != 0 {
			detail = strings.TrimSpace(string(exit.Stderr))
		}
		if request.Operation == "lv-grow-online" && index > 0 {
			return Outcome{Partial: true}, fmt.Errorf("逻辑卷已扩大，但文件系统扩展未完成：%s。请单独重试扩展文件系统", detail)
		}
		return Outcome{Partial: index > 0}, fmt.Errorf("%s 执行失败：%s。请刷新设备状态", operation.tool, detail)
	}
	_, _ = s.run(ctx, "udevadm", "settle", "--timeout=8")
	return Outcome{}, nil
}

func (s *Settings) prepareDiskAction(ctx context.Context, a DiskAction, devices []BlockDevice, offline func(BlockDevice) error) (DiskPlan, error) {
	if a.SizeMiB > (1<<64-1)/diskMiB {
		return DiskPlan{}, errors.New("容量超出范围")
	}
	if strings.HasPrefix(a.Operation, "pv-") || strings.HasPrefix(a.Operation, "vg-") || strings.HasPrefix(a.Operation, "lv-") {
		return s.planLVM(ctx, a, devices, offline)
	}
	device, ok := findBlock(devices, a.Device)
	if !ok || device.Device == "" || device.Device != a.Identity {
		return DiskPlan{}, errors.New("设备已变化，请刷新")
	}
	if err := offline(device); err != nil {
		return DiskPlan{}, err
	}
	if a.Operation == "format" {
		if device.Kind == "part" {
			if err := s.checkDataPartition(ctx, devices, device); err != nil {
				return DiskPlan{}, err
			}
		}
		return s.planFormat(ctx, a, device)
	}
	disk, ok := allocatedDisk(devices, device.Path)
	if !ok {
		return DiskPlan{}, errors.New("找不到分区所属磁盘")
	}
	if err := offlineTree(disk, offline); err != nil {
		return DiskPlan{}, fmt.Errorf("无法对 %s 修改分区表：整块磁盘 %s 必须处于空闲状态。%w", device.Path, disk.Path, err)
	}
	plan := DiskPlan{Target: device.Path, Before: device.Bytes}
	switch a.Operation {
	case "initialize":
		if device.Kind != "disk" || len(device.Children) != 0 || device.Table != "" {
			return DiskPlan{}, errors.New("只能初始化未分区的空白磁盘")
		}
		signatures, err := s.signatures(ctx, device.Path)
		if err != nil {
			return DiskPlan{}, err
		}
		if len(signatures) != 0 {
			return DiskPlan{}, errors.New("磁盘已有数据签名，无法初始化")
		}
		plan.steps = []diskStep{{tool: "sfdisk", args: []string{"--lock=yes", "--", disk.Path}, input: "label: gpt\n"}}
		plan.Destructive = true
		return plan, nil
	case "clear-gpt", "create", "delete", "resize":
	default:
		return DiskPlan{}, errors.New("未知分区操作")
	}
	table, snapshot, err := s.partitionTable(ctx, disk)
	if err != nil {
		return DiskPlan{}, err
	}
	plan.snapshot = snapshot
	if a.Operation == "clear-gpt" {
		if device.Kind != "disk" || table.Label != "gpt" || len(table.Partitions) != 0 || len(device.Children) != 0 || device.Filesystem != "" {
			return DiskPlan{}, errors.New("只能清除没有分区和文件系统的 GPT 磁盘")
		}
		signatures, err := s.signatures(ctx, disk.Path)
		if err != nil {
			return DiskPlan{}, err
		}
		for _, signature := range signatures {
			if signature != "gpt" && signature != "PMBR" {
				return DiskPlan{}, errors.New("磁盘包含其他存储签名")
			}
		}
		plan.After = plan.Before
		plan.Destructive = true
		plan.steps = []diskStep{step("wipefs", "--lock=yes", "--all", "--types", "gpt,PMBR", "--", disk.Path)}
		return plan, nil
	}
	if a.Operation == "create" {
		if device.Kind != "disk" || a.SizeMiB == 0 {
			return DiskPlan{}, errors.New("请选择磁盘并输入分区容量")
		}
		if table.Label == "dos" && (len(table.Partitions) >= 4 || hasExtendedPartition(table)) {
			return DiskPlan{}, errors.New("此 MBR 布局不支持新增主分区")
		}
		start, size, err := freePartitionRange(table, a.StartBytes, a.SizeMiB*diskMiB)
		if err != nil {
			return DiskPlan{}, err
		}
		plan.Before, plan.After = 0, size*table.Sector
		plan.steps = []diskStep{{tool: "sfdisk", args: []string{"--lock=yes", "--append", "--", disk.Path}, input: fmt.Sprintf("start=%d, size=%d, type=L\n", start, size)}}
		return plan, nil
	}
	if device.Kind != "part" || len(device.Children) != 0 {
		return DiskPlan{}, errors.New("请选择未占用的普通分区")
	}
	if hasExtendedPartition(table) {
		return DiskPlan{}, errors.New("暂不支持修改包含扩展分区的 MBR 布局")
	}
	n, err := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(device.Path), "partition"))
	number := strings.TrimSpace(string(n))
	if _, parseErr := strconv.ParseUint(number, 10, 32); err != nil || parseErr != nil || number == "0" {
		return DiskPlan{}, errors.New("无法核对内核分区编号")
	}
	for _, p := range table.Partitions {
		if p.Node != device.Path {
			continue
		}
		if !dataPartitionType(table.Label, p.Type) {
			return DiskPlan{}, errors.New("该分区类型由系统、LVM 或扩展分区管理")
		}
		signatures, err := s.signatures(ctx, device.Path)
		if err != nil {
			return DiskPlan{}, err
		}
		for _, signature := range signatures {
			if mountType(signature) == "" {
				return DiskPlan{}, errors.New("设备有其他存储签名，无法安全修改分区")
			}
		}
		if a.Operation == "delete" {
			plan.Destructive = true
			plan.steps = []diskStep{step("sfdisk", "--lock=yes", "--delete", disk.Path, number)}
			return plan, nil
		}
		size := a.SizeMiB * diskMiB / table.Sector
		limit := table.Last + 1
		for _, next := range table.Partitions {
			if next.Start > p.Start {
				limit = min(limit, next.Start)
			}
		}
		if size == 0 || size == p.Size || p.Start >= limit || size > limit-p.Start || hasExtendedPartition(table) {
			return DiskPlan{}, errors.New("目标容量不变、超出连续空间，或分区布局不支持调整")
		}
		change := diskStep{tool: "sfdisk", args: []string{"--lock=yes", "-N", number, "--", disk.Path}, input: fmt.Sprintf("size=%d\n", size)}
		plan.After = size * table.Sector
		if device.Filesystem == "" && len(signatures) == 0 {
			plan.steps = []diskStep{change}
			return plan, nil
		}
		if device.Filesystem != "ext4" || len(signatures) != 1 {
			return DiskPlan{}, errors.New("带文件系统的分区目前只支持离线调整 ext4")
		}
		plan.steps = []diskStep{step("e2fsck", "-f", "-p", device.Path)}
		if size < p.Size {
			plan.steps = append(plan.steps,
				step("resize2fs", device.Path, strconv.FormatUint(plan.After/1024, 10)+"K"),
				diskStep{tool: "dumpe2fs", args: []string{"-h", device.Path}, verifySize: plan.After},
			)
		}
		plan.steps = append(plan.steps, change)
		plan.steps = append(plan.steps, diskStep{tool: "blockdev", args: []string{"--getsize64", device.Path}, verifySize: plan.After})
		if size > p.Size {
			plan.steps = append(plan.steps, step("resize2fs", device.Path))
		}
		return plan, nil
	}
	return DiskPlan{}, errors.New("无法在分区表中找到当前分区")
}

func ext4Fits(header string, limit uint64) bool {
	count, size := ext4Geometry(header)
	return count != 0 && size != 0 && count <= limit/size
}

func ext4Geometry(header string) (count, size uint64) {
	for _, line := range strings.Split(header, "\n") {
		key, value, _ := strings.Cut(line, ":")
		switch key {
		case "Block count":
			count = number(value)
		case "Block size":
			size = number(value)
		}
	}
	return count, size
}

func (s *Settings) checkDataPartition(ctx context.Context, devices []BlockDevice, device BlockDevice) error {
	disk, ok := allocatedDisk(devices, device.Path)
	if !ok {
		return errors.New("无法确认分区所属的磁盘")
	}
	table, _, err := s.partitionTable(ctx, disk)
	if err != nil {
		return err
	}
	for _, p := range table.Partitions {
		if p.Node == device.Path && dataPartitionType(table.Label, p.Type) {
			return nil
		}
	}
	return errors.New("仅支持操作普通数据分区")
}

func hasExtendedPartition(table partitionTable) bool {
	if table.Label != "dos" {
		return false
	}
	for _, part := range table.Partitions {
		switch strings.TrimLeft(strings.ToLower(part.Type), "0") {
		case "5", "f", "85":
			return true
		}
	}
	return false
}

func dataPartitionType(label, kind string) bool {
	kind = strings.ToLower(kind)
	if label == "dos" {
		switch strings.TrimLeft(kind, "0") {
		case "83", "7", "b", "c":
			return true
		default:
			return false
		}
	}
	return kind == "0fc63daf-8483-4772-8e79-3d69d8477de4" || kind == "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"
}

func freePartitionRange(table partitionTable, startBytes, bytes uint64) (uint64, uint64, error) {
	align := max(1, diskMiB/table.Sector)
	start := max(align, max(table.First, startBytes/table.Sector))
	start = (start + align - 1) / align * align
	end := table.Last + 1
	if startBytes == 0 {
		for {
			before := start
			for _, p := range table.Partitions {
				if start >= p.Start && start < p.Start+p.Size {
					start = (p.Start + p.Size + align - 1) / align * align
				}
			}
			if before == start {
				break
			}
		}
	}
	size := bytes / table.Sector
	if size == 0 || start >= end || size > end-start {
		return 0, 0, errors.New("未分配空间不足")
	}
	for _, p := range table.Partitions {
		if start < p.Start+p.Size && p.Start < start+size {
			return 0, 0, errors.New("新分区会与已有分区重叠")
		}
	}
	return start, size, nil
}

var diskLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,31}$`)

func (s *Settings) planFormat(ctx context.Context, a DiskAction, device BlockDevice) (DiskPlan, error) {
	if (device.Kind != "part" && device.Kind != "lvm") || len(device.Children) != 0 {
		return DiskPlan{}, errors.New("仅可格式化未占用的分区或逻辑卷")
	}
	signatures, err := s.signatures(ctx, device.Path)
	if err != nil {
		return DiskPlan{}, err
	}
	for _, signature := range signatures {
		if mountType(signature) == "" {
			return DiskPlan{}, errors.New("设备含其他存储签名，不能格式化")
		}
	}
	if a.Name != "" && !diskLabel.MatchString(a.Name) {
		return DiskPlan{}, errors.New("卷标只允许字母、数字、点、下划线和短横线")
	}
	var op diskStep
	switch a.Filesystem {
	case "ext4":
		op = step("mkfs.ext4", "-F")
	case "xfs":
		op = step("mkfs.xfs", "-f")
	case "vfat":
		if len(a.Name) > 11 {
			return DiskPlan{}, errors.New("FAT 卷标最多 11 个字符")
		}
		op = step("mkfs.fat", "-F", "32")
	default:
		return DiskPlan{}, errors.New("请选择 ext4、XFS 或 FAT32")
	}
	if a.Name != "" {
		flag := "-L"
		if a.Filesystem == "vfat" {
			flag = "-n"
		}
		op.args = append(op.args, flag, a.Name)
	}
	op.args = append(op.args, device.Path)
	return DiskPlan{Target: device.Path, Before: device.Bytes, After: device.Bytes, Destructive: true, steps: []diskStep{op}, snapshot: strings.Join(signatures, ",")}, nil
}

package hostsettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type lvmRows map[string][]map[string]string

type raidLayout struct {
	members int
	stripes uint64
	mirrors bool
}

var raidLayouts = map[string]raidLayout{
	"raid0":  {members: 2, stripes: 2},
	"raid1":  {members: 2, stripes: 1, mirrors: true},
	"raid4":  {members: 3, stripes: 2},
	"raid5":  {members: 3, stripes: 2},
	"raid6":  {members: 5, stripes: 3},
	"raid10": {members: 4, stripes: 2, mirrors: true},
}

type lvCapacity struct {
	Limit uint64 `json:"limit"`
	Unit  uint64 `json:"unit"`
}

type raidMember struct {
	path string
	free uint64
}

func raidCandidates(pvs []map[string]string, group string) []raidMember {
	var candidates []raidMember
	seen := map[string]bool{}
	for _, pv := range pvs {
		path := pv["pv_name"]
		if pv["vg_name"] != group || !strings.HasPrefix(path, "/dev/") || !strings.HasPrefix(pv["pv_attr"], "a") ||
			strings.Contains(pv["pv_attr"], "m") || seen[path] {
			continue
		}
		seen[path] = true
		candidates = append(candidates, raidMember{path: path, free: number(pv["pv_free"])})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].free == candidates[j].free {
			return candidates[i].path < candidates[j].path
		}
		return candidates[i].free > candidates[j].free
	})
	return candidates
}

func raidCapacity(layout string, extent uint64, candidates []raidMember) lvCapacity {
	spec := raidLayouts[layout]
	if spec.members == 0 || extent == 0 || len(candidates) < spec.members || extent > ^uint64(0)/spec.stripes {
		return lvCapacity{}
	}
	unit := extent * spec.stripes
	extents := candidates[spec.members-1].free / extent
	// 除 RAID0 外，每个数据、镜像或校验成员还要留一个分配单元存放元数据。
	if layout != "raid0" && extents > 0 {
		extents--
	}
	if extents > ^uint64(0)/unit {
		return lvCapacity{}
	}
	return lvCapacity{Limit: extents * unit, Unit: unit}
}

func (s *Settings) planOnlineLVMGrowth(ctx context.Context, a DiskAction, devices []BlockDevice) (DiskPlan, error) {
	block, ok := findBlock(devices, a.Device)
	if !ok || block.Device == "" || block.Device != a.Identity || block.Kind != "lvm" ||
		block.ReadOnly || (block.Filesystem != "ext4" && block.Filesystem != "xfs") || len(block.Children) != 0 || !strings.HasPrefix(block.Path, "/dev/") {
		return DiskPlan{}, errors.New("请选择可写的 ext4 或 XFS 逻辑卷")
	}
	mounts, err := s.currentMounts(ctx)
	if err != nil {
		return DiskPlan{}, err
	}
	var mountpoint string
	for _, mount := range mounts {
		if mount.Device == block.Device && mount.Filesystem == block.Filesystem && mountOption(mount.Options, "rw") {
			mountpoint = mount.Target
			break
		}
	}
	if mountpoint == "" {
		return DiskPlan{}, errors.New("在线扩容要求文件系统以读写方式挂载")
	}
	lvs, snapshot, err := s.loadLVMRows(ctx, "lvs", "lv", "lv_path,lv_uuid,lv_size,vg_name,lv_attr,segtype")
	if err != nil {
		return DiskPlan{}, err
	}
	var lv map[string]string
	for _, row := range lvs {
		if row["lv_path"] != "" && sameMountSource(row["lv_path"], block.Path) {
			lv = row
			break
		}
	}
	if lv == nil || lv["vg_name"] != a.Group || lv["segtype"] != "linear" || !strings.HasPrefix(lv["lv_attr"], "-w") ||
		block.Bytes == 0 || number(lv["lv_size"]) != block.Bytes {
		return DiskPlan{}, errors.New("请选择容量已同步到内核的可写线性逻辑卷")
	}
	var count, size uint64
	var growFilesystem diskStep
	if block.Filesystem == "xfs" {
		var geometry string
		geometry, err = s.run(ctx, "xfs_growfs", "-n", block.Path)
		if err != nil {
			return DiskPlan{}, fmt.Errorf("无法读取 XFS 容量，请确认 xfsprogs 已安装且支持按设备路径扩容：%w", err)
		}
		count, size = xfsDataGeometry(geometry)
		growFilesystem = step("xfs_growfs", "-d", block.Path)
	} else {
		var header string
		header, err = s.run(ctx, "dumpe2fs", "-h", block.Path)
		count, size = ext4Geometry(header)
		growFilesystem = step("resize2fs", block.Path)
	}
	if err != nil || count == 0 || size == 0 || count > block.Bytes/size {
		return DiskPlan{}, errors.New("无法核对文件系统容量")
	}
	plan := DiskPlan{
		Target:   fmt.Sprintf("%s · %s", block.Path, mountpoint),
		snapshot: fmt.Sprintf("%s\n%s\n%d:%d", snapshot, mountpoint, count, size),
	}
	if a.Operation == "lv-grow-filesystem" {
		if count == block.Bytes/size {
			return DiskPlan{}, errors.New("文件系统已使用逻辑卷的全部容量")
		}
		plan.Before, plan.After = count*size, block.Bytes/size*size
		plan.steps = []diskStep{growFilesystem}
		return plan, nil
	}
	vgs, vgSnapshot, err := s.loadLVMRows(ctx, "vgs", "vg", "vg_name,vg_uuid,vg_free,vg_extent_size")
	if err != nil {
		return DiskPlan{}, err
	}
	for _, vg := range vgs {
		if vg["vg_name"] != a.Group {
			continue
		}
		free, extent := number(vg["vg_free"]), number(vg["vg_extent_size"])
		if extent == 0 || free > ^uint64(0)-block.Bytes || a.SizeMiB > ^uint64(0)/diskMiB {
			return DiskPlan{}, errors.New("卷组容量或分配单位无效")
		}
		target := a.SizeMiB * diskMiB
		if a.UseAllFree {
			target = block.Bytes + free/extent*extent
		}
		if target <= block.Bytes || target-block.Bytes > free || target%extent != 0 {
			return DiskPlan{}, errors.New("目标容量必须大于当前容量、按卷组分配单位对齐，且不超过卷组空闲容量")
		}
		plan.Before, plan.After = block.Bytes, target
		plan.snapshot += vgSnapshot
		plan.steps = []diskStep{
			step("lvextend", "--yes", "--extents", strconv.FormatUint(target/extent, 10), "--", lv["lv_path"]),
			{tool: "blockdev", args: []string{"--getsize64", block.Path}, verifySize: target},
			growFilesystem,
		}
		return plan, nil
	}
	return DiskPlan{}, errors.New("所属卷组已变化，请刷新")
}

func xfsDataGeometry(output string) (count, size uint64) {
	for _, line := range strings.Split(output, "\n") {
		key, data, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "data" {
			continue
		}
		for _, field := range strings.FieldsFunc(data, func(r rune) bool { return r == ' ' || r == '\t' || r == ',' }) {
			name, value, _ := strings.Cut(field, "=")
			switch name {
			case "bsize":
				size = number(value)
			case "blocks":
				count = number(value)
			}
		}
		break
	}
	return count, size
}

func (s *Settings) loadLVMRows(ctx context.Context, tool, key, columns string) ([]map[string]string, string, error) {
	raw, err := s.run(ctx, tool, "--reportformat", "json", "--units", "b", "--nosuffix", "-o", columns)
	var report struct{ Report []lvmRows }
	if err != nil || json.Unmarshal([]byte(raw), &report) != nil || report.Report == nil {
		return nil, "", errors.New("无法读取 LVM 元数据，请确认服务器安装了 lvm2")
	}
	var rows []map[string]string
	for _, part := range report.Report {
		rows = append(rows, part[key]...)
	}
	return rows, raw, nil
}

func (s *Settings) planLVM(ctx context.Context, a DiskAction, devices []BlockDevice, offline func(BlockDevice) error) (DiskPlan, error) {
	pvs, pvSnapshot, err := s.loadLVMRows(ctx, "pvs", "pv", "pv_name,pv_uuid,pv_used,pv_free,pv_attr,vg_name")
	if err != nil {
		return DiskPlan{}, err
	}
	vgs, vgSnapshot, err := s.loadLVMRows(ctx, "vgs", "vg", "vg_name,vg_uuid,vg_size,vg_free,vg_extent_size,lv_count,pv_count")
	if err != nil {
		return DiskPlan{}, err
	}
	lvs, lvSnapshot, err := s.loadLVMRows(ctx, "lvs", "lv", "lv_path,lv_uuid,lv_size,vg_name,lv_name,lv_attr,segtype")
	if err != nil {
		return DiskPlan{}, err
	}
	plan := DiskPlan{Target: a.Group, snapshot: pvSnapshot + vgSnapshot + lvSnapshot}
	var group map[string]string
	for _, row := range vgs {
		if row["vg_name"] == a.Group {
			group = row
			break
		}
	}
	if a.Group != "" && !diskLabel.MatchString(a.Group) {
		return DiskPlan{}, errors.New("无效的卷组名称")
	}
	if a.Name != "" && (!diskLabel.MatchString(a.Name) || a.Name == "snapshot" || a.Name == "pvmove") {
		return DiskPlan{}, errors.New("无效的逻辑卷名称")
	}
	block := BlockDevice{}
	var pv map[string]string
	switch a.Operation {
	case "pv-create", "pv-remove", "vg-create", "vg-extend", "vg-reduce", "lv-remove", "lv-resize":
		var ok bool
		block, ok = findBlock(devices, a.Device)
		if !ok || block.Device == "" || block.Device != a.Identity {
			return DiskPlan{}, errors.New("设备已变化，请刷新")
		}
		if err := offline(block); err != nil {
			return DiskPlan{}, err
		}
		if len(block.Children) != 0 {
			return DiskPlan{}, errors.New("设备还有依赖卷或分区")
		}
		for _, row := range pvs {
			if sameMountSource(row["pv_name"], block.Path) {
				pv = row
				break
			}
		}
		plan.Target = block.Path
	}
	sizeArg := strconv.FormatUint(a.SizeMiB, 10) + "M"
	switch a.Operation {
	case "pv-create":
		if (block.Kind != "disk" && block.Kind != "part") || pv != nil {
			return DiskPlan{}, errors.New("请选择未初始化的磁盘或分区")
		}
		if block.Kind == "part" {
			if err := s.checkDataPartition(ctx, devices, block); err != nil {
				return DiskPlan{}, err
			}
		}
		signatures, err := s.signatures(ctx, block.Path)
		if err != nil {
			return DiskPlan{}, err
		}
		if len(signatures) != 0 {
			return DiskPlan{}, errors.New("设备已有文件系统或分区表")
		}
		plan.steps = []diskStep{step("pvcreate", "--yes", "--", block.Path)}
	case "pv-remove":
		if pv == nil || pv["vg_name"] != "" {
			return DiskPlan{}, errors.New("先将物理卷从所属卷组移除")
		}
		plan.Destructive = true
		plan.steps = []diskStep{step("pvremove", "--yes", "--", pv["pv_name"])}
	case "vg-create", "vg-extend":
		if a.Group == "" || pv == nil || pv["vg_name"] != "" {
			return DiskPlan{}, errors.New("请选择未加入卷组的物理卷并指定卷组")
		}
		if (a.Operation == "vg-create") == (group != nil) {
			return DiskPlan{}, errors.New("卷组已存在或所选卷组不存在")
		}
		tool := "vgcreate"
		if a.Operation == "vg-extend" {
			tool = "vgextend"
		}
		plan.Target = fmt.Sprintf("%s · %s", a.Group, block.Path)
		plan.steps = []diskStep{step(tool, "--", a.Group, pv["pv_name"])}
	case "vg-reduce":
		if group == nil || number(group["pv_count"]) < 2 || pv == nil || pv["vg_name"] != a.Group || pv["pv_used"] != "0" {
			return DiskPlan{}, errors.New("只能移除未分配空间的成员，且卷组须保留至少一个物理卷")
		}
		plan.steps = []diskStep{step("vgreduce", "--", a.Group, pv["pv_name"])}
	case "vg-remove":
		if group == nil || group["lv_count"] != "0" {
			return DiskPlan{}, errors.New("只能删除没有逻辑卷的卷组")
		}
		plan.Destructive = true
		plan.steps = []diskStep{step("vgremove", "--yes", "--", a.Group)}
	case "lv-create":
		if group == nil || a.Name == "" || a.SizeMiB == 0 || a.SizeMiB*diskMiB > number(group["vg_free"]) {
			return DiskPlan{}, errors.New("请输入新的逻辑卷名称和有效容量")
		}
		for _, row := range lvs {
			if row["vg_name"] == a.Group && row["lv_name"] == a.Name {
				return DiskPlan{}, errors.New("该逻辑卷已存在")
			}
		}
		layout := a.Layout
		if layout == "" {
			layout = "linear"
		}
		extent := number(group["vg_extent_size"])
		plan.Target, plan.After = a.Group+"/"+a.Name, a.SizeMiB*diskMiB
		args := []string{"--yes", "--type", layout, "--name", a.Name}
		if layout != "linear" {
			spec, ok := raidLayouts[layout]
			if !ok {
				return DiskPlan{}, errors.New("不支持该逻辑卷布局")
			}
			candidates := raidCandidates(pvs, a.Group)
			capacity := raidCapacity(layout, extent, candidates)
			if capacity.Limit == 0 || plan.After > capacity.Limit || plan.After%capacity.Unit != 0 {
				return DiskPlan{}, errors.New("物理卷数量或可分配空间不足，或容量未按 RAID 分配单位对齐")
			}
			args = append(args, "--alloc", "normal")
			if spec.stripes > 1 {
				args = append(args, "--stripes", strconv.FormatUint(spec.stripes, 10))
			}
			if spec.mirrors {
				args = append(args, "--mirrors", "1")
			}
			for _, member := range candidates[:spec.members] {
				plan.Members = append(plan.Members, member.path)
			}
		}
		if extent == 0 || plan.After%extent != 0 {
			return DiskPlan{}, errors.New("目标容量必须与卷组分配单位对齐")
		}
		args = append(args, "--extents", strconv.FormatUint(plan.After/extent, 10), "--", a.Group)
		plan.steps = []diskStep{step("lvcreate", append(args, plan.Members...)...)}
	case "lv-remove", "lv-resize":
		var lv map[string]string
		for _, row := range lvs {
			if row["lv_path"] != "" && sameMountSource(row["lv_path"], block.Path) {
				lv = row
				break
			}
		}
		if block.Kind != "lvm" || lv == nil || lv["segtype"] != "linear" || !strings.HasPrefix(lv["lv_attr"], "-w") {
			return DiskPlan{}, errors.New("请选择未挂载的可写线性逻辑卷")
		}
		plan.Before = number(lv["lv_size"])
		if a.Operation == "lv-remove" {
			plan.Destructive = true
			plan.steps = []diskStep{step("lvremove", "--yes", "--", lv["lv_path"])}
			return plan, nil
		}
		plan.After = a.SizeMiB * diskMiB
		if group == nil || group["vg_name"] != lv["vg_name"] || plan.After == 0 || plan.Before == plan.After {
			return DiskPlan{}, errors.New("目标卷组或容量不正确")
		}
		extent := number(group["vg_extent_size"])
		if extent == 0 || plan.After%extent != 0 {
			return DiskPlan{}, errors.New("目标容量必须与卷组分配单位对齐")
		}
		if plan.After > plan.Before && plan.After-plan.Before > number(group["vg_free"]) {
			return DiskPlan{}, errors.New("卷组空间不足")
		}
		signatures, err := s.signatures(ctx, block.Path)
		if err != nil {
			return DiskPlan{}, err
		}
		args := []string{"--yes", "--size", sizeArg}
		switch {
		case block.Filesystem == "" && len(signatures) == 0:
		case block.Filesystem == "ext4" && len(signatures) == 1:
			args = append(args, "--resizefs")
		default:
			return DiskPlan{}, errors.New("目前只支持调整空白卷或离线 ext4 逻辑卷")
		}
		plan.steps = []diskStep{step("lvresize", append(args, "--", lv["lv_path"])...)}
	default:
		return DiskPlan{}, errors.New("未知 LVM 操作")
	}
	return plan, nil
}

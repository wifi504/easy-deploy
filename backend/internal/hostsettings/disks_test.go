package hostsettings

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestRAIDCapacityUsesSmallestEligibleMember(t *testing.T) {
	const extent = 4 * diskMiB
	pvs := []map[string]string{
		{"vg_name": "data", "pv_name": "/dev/sdb", "pv_attr": "a--", "pv_free": "419430400"},
		{"vg_name": "data", "pv_name": "/dev/sdc", "pv_attr": "a--", "pv_free": "209715200"},
		{"vg_name": "data", "pv_name": "/dev/sdd", "pv_attr": "a-m", "pv_free": "838860800"},
	}
	candidates := raidCandidates(pvs, "data")
	if got := raidCapacity("raid0", extent, candidates); got.Limit != 400*diskMiB || got.Unit != 8*diskMiB {
		t.Fatalf("RAID 0 容量：%+v", got)
	}
	if got := raidCapacity("raid1", extent, candidates); got.Limit != 196*diskMiB || got.Unit != extent {
		t.Fatalf("RAID 1 容量应扣除元数据：%+v", got)
	}
	if got := raidCapacity("raid5", extent, candidates); got.Limit != 0 {
		t.Fatalf("缺失的物理卷不得计入 RAID 5：%+v", got)
	}
	s := &Settings{run: func(_ context.Context, name string, _ ...string) (string, error) {
		switch name {
		case "pvs":
			raw, err := json.Marshal(map[string][]lvmRows{"report": {{"pv": pvs}}})
			return string(raw), err
		case "vgs":
			return `{"report":[{"vg":[{"vg_name":"data","vg_free":"629145600","vg_extent_size":"4194304"}]}]}`, nil
		case "lvs":
			return `{"report":[{"lv":[]}]}`, nil
		default:
			t.Fatalf("意外命令：%s", name)
			return "", nil
		}
	}}
	request := DiskAction{Operation: "lv-create", Group: "data", Name: "mirror", Layout: "raid1", SizeMiB: 196}
	plan, err := s.planLVM(t.Context(), request, nil, nil)
	if err != nil || len(plan.steps) != 1 || strings.Join(plan.steps[0].args, " ") !=
		"--yes --type raid1 --name mirror --alloc normal --mirrors 1 --extents 49 -- data /dev/sdb /dev/sdc" {
		t.Fatalf("RAID 1 创建计划不正确：%+v，%v", plan, err)
	}
	request.SizeMiB = 200
	if _, err := s.planLVM(t.Context(), request, nil, nil); err == nil {
		t.Fatal("应拒绝超过实际镜像容量的请求")
	}
}

func TestAppendPendingMounts(t *testing.T) {
	config := []byte("UUID=root / ext4 defaults 0 1\nUUID=test /mnt/disk2 ext4 defaults,nofail 0 0\nUUID=manual /mnt/manual ext4 noauto 0 0\n")
	mounts := appendPendingMounts([]Mount{{Path: "/", Source: "/dev/root"}}, config)
	if len(mounts) != 2 {
		t.Fatalf("挂载列表应包含当前挂载和待开机挂载，实际为 %+v", mounts)
	}
	if pending := mounts[1]; pending.Path != "/mnt/disk2" || !pending.Pending || pending.CanCancelAutomatic != (runtime.GOOS != "windows") {
		t.Fatalf("待开机挂载条目不正确：%+v", pending)
	}
}

func TestOnlineExt4GrowthPlansRootAndFilesystemRetry(t *testing.T) {
	const device = "/dev/ubuntu-vg/root"
	options := "rw,relatime"
	filesystem := "ext4"
	header := "Block count: 2048\nBlock size: 4096\n"
	s := &Settings{run: func(_ context.Context, name string, _ ...string) (string, error) {
		switch name {
		case "lsblk":
			return `{"blockdevices":[{"path":"/dev/ubuntu-vg/root","type":"lvm","maj:min":"253:0","size":8388608,"fstype":"` + filesystem + `"}]}`, nil
		case "findmnt":
			return `{"filesystems":[{"target":"/","source":"/dev/ubuntu-vg/root","maj:min":"253:0","fstype":"` + filesystem + `","options":"` + options + `"}]}`, nil
		case "lvs":
			return `{"report":[{"lv":[{"lv_path":"/dev/ubuntu-vg/root","lv_size":"8388608","vg_name":"ubuntu-vg","lv_attr":"-wi-ao----","segtype":"linear"}]}]}`, nil
		case "vgs":
			return `{"report":[{"vg":[{"vg_name":"ubuntu-vg","vg_free":"4194304","vg_extent_size":"4194304"}]}]}`, nil
		case "dumpe2fs":
			return header, nil
		case "xfs_growfs":
			return "data     = bsize=4096 blocks=1024, imaxpct=25\nlog =internal log bsize=4096 blocks=512, version=2\n", nil
		default:
			t.Fatalf("意外命令：%s", name)
			return "", nil
		}
	}}
	request := DiskAction{Operation: "lv-grow-online", Device: device, Identity: "253:0", Group: "ubuntu-vg", UseAllFree: true}
	plan, err := s.PlanDiskAction(t.Context(), request)
	if err != nil || plan.After != 12*diskMiB || len(plan.steps) != 3 ||
		plan.steps[0].tool != "lvextend" || plan.steps[1].verifySize != 12*diskMiB || plan.steps[2].tool != "resize2fs" {
		t.Fatalf("根卷在线扩容计划不正确：%+v，%v", plan, err)
	}
	request.UseAllFree, request.SizeMiB = false, 4
	if _, err := s.PlanDiskAction(t.Context(), request); err == nil {
		t.Fatal("在线扩容不得缩小逻辑卷")
	}
	request.Operation = "lv-grow-filesystem"
	if _, err := s.PlanDiskAction(t.Context(), request); err == nil {
		t.Fatal("已占满逻辑卷的文件系统不需要扩展")
	}
	header = "Block count: 1024\nBlock size: 4096\n"
	retry, err := s.PlanDiskAction(t.Context(), request)
	if err != nil || retry.Before != 4*diskMiB || retry.After != 8*diskMiB || len(retry.steps) != 1 || retry.steps[0].tool != "resize2fs" {
		t.Fatalf("文件系统重试不应修改逻辑卷：%+v，%v", retry, err)
	}
	options = "ro,relatime"
	if _, err := s.PlanDiskAction(t.Context(), request); err == nil {
		t.Fatal("只读挂载不得在线扩容")
	}
	filesystem, options = "xfs", "rw,relatime"
	retry, err = s.PlanDiskAction(t.Context(), request)
	if err != nil || retry.Before != 4*diskMiB || retry.After != 8*diskMiB || len(retry.steps) != 1 ||
		retry.steps[0].tool != "xfs_growfs" || strings.Join(retry.steps[0].args, " ") != "-d "+device {
		t.Fatalf("XFS 重试应只扩展文件系统：%+v，%v", retry, err)
	}
	request.Operation, request.UseAllFree = "lv-grow-online", true
	plan, err = s.PlanDiskAction(t.Context(), request)
	if err != nil || plan.After != 12*diskMiB || len(plan.steps) != 3 || plan.steps[2].tool != "xfs_growfs" {
		t.Fatalf("XFS 在线扩容计划不正确：%+v，%v", plan, err)
	}
}

func TestSMARTKeepsFailingHealthReport(t *testing.T) {
	s := &Settings{run: func(_ context.Context, name string, _ ...string) (string, error) {
		if name == "lsblk" {
			return `{"blockdevices":[{"name":"sdb","path":"/dev/sdb","type":"disk","maj:min":"8:16","size":2147483648}]}`, nil
		}
		return `{"smartctl":{"output":["SMART report","Error log"]},"smart_status":{"passed":false},"temperature":{"current":44},"nvme_smart_health_information_log":{"media_errors":0}}`, errors.New("exit status 8")
	}}
	report, err := s.SMART(t.Context(), "/dev/sdb", "8:16")
	if err != nil || report.Passed == nil || *report.Passed || report.Temperature == nil || *report.Temperature != 44 || report.MediaErrors == nil || len(report.Output) != 2 {
		t.Fatalf("SMART 异常报告未保留：%+v %v", report, err)
	}
}

func TestPartitionRangeAndShrinkValidation(t *testing.T) {
	const layout = `{"label":"gpt","sectorsize":512,"firstlba":34,"lastlba":20000,"partitions":[{"node":"/dev/sdb1","start":2048,"size":4096}]}`
	var table partitionTable
	if err := json.Unmarshal([]byte(layout), &table); err != nil {
		t.Fatal(err)
	}
	start, size, err := freePartitionRange(table, 0, diskMiB)
	if err != nil || start != 6144 || size != 2048 {
		t.Fatalf("未分配范围计算错误：%d %d %v", start, size, err)
	}
	if _, _, err := freePartitionRange(table, diskMiB, diskMiB); err == nil {
		t.Fatal("新分区不得覆盖已有分区")
	}
	if !ext4Fits("Block count: 256\nBlock size: 4096\n", diskMiB) || ext4Fits("Block count: 257\nBlock size: 4096\n", diskMiB) || ext4Fits("", diskMiB) {
		t.Fatal("缩小分区前必须核实实际文件系统容量")
	}
}

func TestBlockDevicesKeepUnmountedPartitions(t *testing.T) {
	s := &Settings{run: func(_ context.Context, name string, args ...string) (string, error) {
		if name != "lsblk" || !strings.Contains(strings.Join(args, " "), "--tree") {
			t.Fatalf("意外命令：%s %v", name, args)
		}
		return `{"blockdevices":[{"name":"sdb","path":"/dev/sdb","type":"disk","maj:min":"8:16","size":2147483648,"start":null,"ro":false,"children":[{"name":"sdb1","path":"/dev/sdb1","type":"part","maj:min":"8:17","size":1048576,"start":"2048","fstype":"ext4","uuid":"test-1","ro":false}]}]}`, nil
	}}
	devices, err := s.blockDevices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	partition, found := findBlock(devices, "/dev/sdb1")
	if !found || partition.Filesystem != "ext4" || partition.Start == nil || partition.Start.String() != "2048" {
		t.Fatalf("分区信息：%+v", partition)
	}
}

func TestFstabTargetMatchesExactEscapedPath(t *testing.T) {
	const config = "# 用户配置\nUUID=one /mnt/data ext4 defaults 0 2\nUUID=two /mnt/test\\040disk ext4 defaults 0 2\n"
	index, err := fstabEntry([]byte(config), "/mnt/test disk")
	if err != nil || index != 2 {
		t.Fatalf("挂载配置位置：%d，%v", index, err)
	}
	_, err = fstabEntry([]byte(config+"UUID=three /mnt/test\\040disk ext4 defaults 0 2\n"), "/mnt/test disk")
	if err == nil {
		t.Fatal("重复配置应拒绝修改")
	}
}

func TestMountTargetProtectsSystemPaths(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("挂载目录按 Linux 路径语义检查")
	}
	for _, target := range []string{"/", "/etc/test", "/run/test", "/var/lib/docker", "/mnt/../etc", "/root/.easy-deploy/test"} {
		if validMountTarget(target) {
			t.Errorf("接受了受保护路径 %s", target)
		}
	}
	if !validMountTarget("/mnt/test disk") {
		t.Fatal("应允许普通测试挂载目录")
	}
}

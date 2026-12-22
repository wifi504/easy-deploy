package hostsettings

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const mib = uint64(1 << 20)

type Volume struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Group      string `json:"group"`
	Path       string `json:"path"`
	Mount      string `json:"mount"`
	Type       string `json:"type"`
	Bytes      uint64 `json:"bytes"`
	Free       uint64 `json:"free"`
	GroupBytes uint64 `json:"groupBytes,omitempty"`
	CanGrow    bool   `json:"canGrow"`
	Reason     string `json:"reason,omitempty"`
	extent     uint64
}

type Mount struct {
	Path    string `json:"path"`
	Source  string `json:"source"`
	Type    string `json:"type"`
	Bytes   uint64 `json:"bytes"`
	Used    uint64 `json:"used"`
	Device  string `json:"maj:min"`
	Options string `json:"options"`
}

type Storage struct {
	Mounts  []Mount  `json:"mounts"`
	Volumes []Volume `json:"volumes"`
	Error   string   `json:"error,omitempty"`
}

type Growth struct {
	ID             string `json:"id"`
	AddMiB         uint64 `json:"addMiB"`
	ExpectedBytes  uint64 `json:"expectedBytes"`
	ExpectedMount  string `json:"expectedMount"`
	ExpectedTarget uint64 `json:"expectedTarget"`
}

type GrowthPreview struct {
	Volume    Volume `json:"volume"`
	CurrentFS uint64 `json:"currentFS"`
	Target    uint64 `json:"target"`
	Remaining uint64 `json:"remaining"`
}

func number(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return n
}

func (s *Settings) Storage(ctx context.Context) Storage {
	out := Storage{Mounts: []Mount{}, Volumes: []Volume{}}
	raw, err := s.run(ctx, "findmnt", "--json", "--bytes", "--list", "--real", "--output", "TARGET,SOURCE,FSTYPE,SIZE,USED,MAJ:MIN,OPTIONS")
	if err == nil {
		var payload struct {
			Filesystems []struct {
				Target  string
				Source  string
				Fstype  string
				Size    json.Number
				Used    json.Number
				Device  string `json:"maj:min"`
				Options string
			}
		}
		if err = json.Unmarshal([]byte(raw), &payload); err == nil {
			for _, m := range payload.Filesystems {
				out.Mounts = append(out.Mounts, Mount{Path: m.Target, Source: m.Source, Type: m.Fstype, Bytes: number(string(m.Size)), Used: number(string(m.Used)), Device: m.Device, Options: m.Options})
			}
		}
	}
	if err != nil {
		out.Error = "无法读取挂载点"
	}
	raw, err = s.run(ctx, "lvs", "--reportformat", "json", "--units", "b", "--nosuffix", "-o",
		"lv_uuid,lv_name,lv_path,lv_size,vg_name,vg_size,vg_free,vg_extent_size,lv_kernel_major,lv_kernel_minor,lv_attr,segtype")
	if err != nil {
		out.Error = strings.Trim(out.Error+" · 无法读取 LVM 卷，或主机未安装 LVM 工具", " ·")
		return out
	}
	var report struct {
		Report []struct {
			LV []map[string]string `json:"lv"`
		}
	}
	if json.Unmarshal([]byte(raw), &report) != nil {
		out.Error = "无法解析 LVM 卷信息"
		return out
	}
	for _, block := range report.Report {
		for _, row := range block.LV {
			v := Volume{ID: row["lv_uuid"], Name: row["lv_name"], Group: row["vg_name"], Path: row["lv_path"], Bytes: number(row["lv_size"]), Free: number(row["vg_free"]), GroupBytes: number(row["vg_size"]), extent: number(row["vg_extent_size"])}
			device := row["lv_kernel_major"] + ":" + row["lv_kernel_minor"]
			var mounts []Mount
			for _, m := range out.Mounts {
				if m.Device == device {
					mounts = append(mounts, m)
				}
			}
			if len(mounts) == 1 {
				v.Mount, v.Type = mounts[0].Path, mounts[0].Type
			}
			switch {
			case row["segtype"] != "linear" || !strings.HasPrefix(row["lv_attr"], "-w"):
				v.Reason = "只支持普通可写的线性逻辑卷"
			case !path.IsAbs(v.Mount) || !path.IsAbs(v.Path) || !strings.HasPrefix(v.Path, "/dev/") || v.extent == 0 || v.Bytes == 0:
				v.Reason = "无法确认逻辑卷的唯一挂载点"
			case !strings.Contains(","+mounts[0].Options+",", ",rw,") || (v.Type != "ext4" && v.Type != "xfs"):
				v.Reason = "只支持已读写挂载的 ext4 或 XFS"
			default:
				v.CanGrow = true
			}
			out.Volumes = append(out.Volumes, v)
		}
	}
	return out
}

var xfsGeometry = regexp.MustCompile(`(?m)^data\s*=\s*bsize=([0-9]+)\s+blocks=([0-9]+)`)

func (s *Settings) fsBytes(ctx context.Context, v Volume) (uint64, error) {
	var count, size uint64
	if v.Type == "xfs" {
		raw, _ := s.run(ctx, "xfs_info", v.Mount)
		if m := xfsGeometry.FindStringSubmatch(raw); m != nil {
			size, count = number(m[1]), number(m[2])
		}
	} else {
		raw, _ := s.run(ctx, "dumpe2fs", "-h", v.Path)
		for _, line := range strings.Split(raw, "\n") {
			key, value, _ := strings.Cut(line, ":")
			switch key {
			case "Block count":
				count = number(value)
			case "Block size":
				size = number(value)
			}
		}
	}
	if size == 0 || count == 0 || count > math.MaxUint64/size {
		return 0, errors.New("无法读取文件系统实际容量")
	}
	return size * count, nil
}

func (s *Settings) Preview(ctx context.Context, req Growth, filesystemOnly bool) (GrowthPreview, error) {
	for _, v := range s.Storage(ctx).Volumes {
		if v.ID != req.ID {
			continue
		}
		if !v.CanGrow {
			return GrowthPreview{}, errors.New(v.Reason)
		}
		currentFS, err := s.fsBytes(ctx, v)
		if err != nil {
			return GrowthPreview{}, err
		}
		p := GrowthPreview{Volume: v, CurrentFS: currentFS, Target: v.Bytes, Remaining: v.Free}
		if filesystemOnly {
			if v.Bytes <= currentFS || v.Bytes-currentFS < v.extent {
				return GrowthPreview{}, errors.New("文件系统没有可继续扩展的空间")
			}
			return p, nil
		}
		if req.AddMiB == 0 || req.AddMiB >= math.MaxUint64/mib {
			return GrowthPreview{}, errors.New("请输入要增加的 MiB 数")
		}
		add := req.AddMiB * mib
		extents := (add-1)/v.extent + 1
		if extents > v.Free/v.extent || extents > (math.MaxUint64-v.Bytes)/v.extent {
			return GrowthPreview{}, errors.New("卷组空闲空间不足")
		}
		actual := extents * v.extent
		p.Target, p.Remaining = v.Bytes+actual, v.Free-actual
		return p, nil
	}
	return GrowthPreview{}, errors.New("找不到该逻辑卷")
}

func (s *Settings) grow(ctx context.Context, req Growth, filesystemOnly bool) (Outcome, error) {
	p, err := s.Preview(ctx, req, filesystemOnly)
	if err != nil {
		return Outcome{}, err
	}
	v := p.Volume
	if req.ExpectedBytes != v.Bytes || req.ExpectedMount != v.Mount || req.ExpectedTarget != p.Target {
		return Outcome{}, errors.New("逻辑卷容量已经变化，需要重新预检")
	}
	partial := Outcome{Partial: true, Message: "逻辑卷已扩大，但文件系统扩展尚未确认。请刷新状态后使用「继续扩展文件系统」。"}
	if !filesystemOnly {
		extents := strconv.FormatUint(p.Target/v.extent, 10)
		if err := s.command(ctx, "无法确认逻辑卷已扩展，请刷新存储状态", "lvextend", "--yes", "--extents", extents, "--", v.Path); err != nil {
			return Outcome{}, err
		}
		current, err := s.Preview(ctx, req, true)
		if err != nil || current.Target != p.Target || current.Volume.Mount != v.Mount || current.Volume.Type != v.Type || current.Volume.Path != v.Path {
			return partial, errors.New(partial.Message)
		}
	}
	tool, target := "resize2fs", v.Path
	if v.Type == "xfs" {
		tool, target = "xfs_growfs", v.Mount
	}
	if err := s.command(ctx, "文件系统扩展失败", tool, target); err != nil {
		return partial, err
	}
	n, err := s.fsBytes(ctx, v)
	if err != nil || n <= p.CurrentFS || n > p.Target || p.Target-n >= v.extent {
		return partial, errors.New("无法核实扩容后的文件系统容量")
	}
	return Outcome{Message: "文件系统容量已验证"}, nil
}

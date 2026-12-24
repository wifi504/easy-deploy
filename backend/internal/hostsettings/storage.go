package hostsettings

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type Volume struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Group      string `json:"group"`
	Path       string `json:"path"`
	Device     string `json:"device"`
	Mount      string `json:"mount"`
	Type       string `json:"type"`
	Bytes      uint64 `json:"bytes"`
	Free       uint64 `json:"free"`
	GroupBytes uint64 `json:"groupBytes,omitempty"`
	Layout     string `json:"layout,omitempty"`
}

type Mount struct {
	Path               string  `json:"path"`
	Source             string  `json:"source"`
	Type               string  `json:"type"`
	Bytes              uint64  `json:"bytes"`
	Used               uint64  `json:"used"`
	Available          *uint64 `json:"available,omitempty"`
	CanUnmount         bool    `json:"canUnmount"`
	Device             string  `json:"maj:min"`
	Options            string  `json:"options"`
	Pending            bool    `json:"pending,omitempty"`
	CanCancelAutomatic bool    `json:"canCancelAutomatic,omitempty"`
}

type Storage struct {
	Mounts     []Mount  `json:"mounts"`
	Volumes    []Volume `json:"volumes"`
	MountError string   `json:"mountError,omitempty"`
	Error      string   `json:"error,omitempty"`
}

func number(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return n
}

func (s *Settings) Mounts(ctx context.Context) ([]Mount, error) {
	mounts := []Mount{}
	raw, err := s.run(ctx, "findmnt", "--json", "--bytes", "--list", "--real", "--output", "TARGET,SOURCE,FSTYPE,SIZE,USED,AVAIL,MAJ:MIN,OPTIONS")
	if err == nil {
		var payload struct {
			Filesystems []struct {
				Target  string
				Source  string
				Fstype  string
				Size    json.Number
				Used    json.Number
				Avail   json.Number
				Device  string `json:"maj:min"`
				Options string
			}
		}
		if err = json.Unmarshal([]byte(raw), &payload); err == nil {
			for _, m := range payload.Filesystems {
				mount := Mount{Path: m.Target, Source: m.Source, Type: m.Fstype, Bytes: number(string(m.Size)), Used: number(string(m.Used)), Device: m.Device, Options: m.Options,
					CanUnmount: validMountTarget(m.Target) && strings.HasPrefix(m.Source, "/dev/") && mountType(m.Fstype) != ""}
				if m.Avail != "" {
					available := number(string(m.Avail))
					mount.Available = &available
				}
				mounts = append(mounts, mount)
			}
		}
	}
	if err != nil {
		return mounts, errors.New("无法读取挂载点")
	}
	return mounts, nil
}

func (s *Settings) Storage(ctx context.Context) Storage {
	mounts, mountErr := s.Mounts(ctx)
	out := Storage{Mounts: mounts, Volumes: []Volume{}}
	if mountErr != nil {
		out.MountError = mountErr.Error()
	}
	raw, err := s.run(ctx, "lvs", "--reportformat", "json", "--units", "b", "--nosuffix", "-o",
		"lv_uuid,lv_name,lv_path,lv_size,vg_name,vg_size,vg_free,lv_kernel_major,lv_kernel_minor,lv_layout")
	if err != nil {
		out.Error = "无法读取 LVM 卷，或主机未安装 LVM 工具"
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
			v := Volume{ID: row["lv_uuid"], Name: row["lv_name"], Group: row["vg_name"], Path: row["lv_path"], Bytes: number(row["lv_size"]), Free: number(row["vg_free"]), GroupBytes: number(row["vg_size"])}
			v.Layout = row["lv_layout"]
			device := row["lv_kernel_major"] + ":" + row["lv_kernel_minor"]
			v.Device = device
			var mounts []Mount
			for _, m := range out.Mounts {
				if m.Device == device {
					mounts = append(mounts, m)
				}
			}
			if len(mounts) == 1 {
				v.Mount, v.Type = mounts[0].Path, mounts[0].Type
			}
			out.Volumes = append(out.Volumes, v)
		}
	}
	return out
}

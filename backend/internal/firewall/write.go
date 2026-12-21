package firewall

import (
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type RuleInput struct {
	Action    string `json:"action"`
	Direction string `json:"direction"`
	Protocol  string `json:"protocol"`
	Port      string `json:"port"`
	Peer      string `json:"peer"`
	Local     string `json:"local,omitempty"`
	Remark    string `json:"remark,omitempty"`
}

var portPattern = regexp.MustCompile("^[0-9]{1,5}([:-][0-9]{1,5})?$")

func (r RuleInput) Validate() (RuleInput, error) {
	if r.Action == "" {
		r.Action = "allow"
	}
	if r.Action != "allow" && r.Action != "deny" && r.Action != "reject" {
		return r, errors.New("无效的规则动作")
	}
	if r.Direction != "in" && r.Direction != "out" {
		return r, errors.New("无效的规则方向")
	}
	if r.Protocol != "tcp" && r.Protocol != "udp" {
		return r, errors.New("协议必须是 TCP 或 UDP")
	}
	if !portPattern.MatchString(r.Port) {
		return r, errors.New("请输入单个端口或端口范围")
	}
	first, last, ranged := strings.Cut(strings.ReplaceAll(r.Port, "-", ":"), ":")
	start, _ := strconv.Atoi(first)
	end := start
	if ranged {
		end, _ = strconv.Atoi(last)
	}
	if start < 1 || end < start || end > 65535 {
		return r, errors.New("端口范围必须在 1–65535 之间")
	}
	r.Port = strconv.Itoa(start)
	if end > start {
		r.Port += ":" + strconv.Itoa(end)
	}
	r.Peer = strings.TrimSpace(r.Peer)
	r.Remark = strings.TrimSpace(r.Remark)
	if len(r.Remark) > 120 || strings.ContainsAny(r.Remark, "\r\n\t\x00\\\"'#") {
		return r, errors.New("备注不能包含换行、引号、反斜杠或井号，且最长 120 字节")
	}
	switch {
	case r.Peer == "" || r.Peer == "any":
		r.Peer = "any"
	default:
		if address, err := netip.ParseAddr(r.Peer); err == nil && address.Zone() == "" && !address.Is4In6() {
			r.Peer = address.String()
		} else if prefix, err := netip.ParsePrefix(r.Peer); err == nil && !prefix.Addr().Is4In6() {
			r.Peer = prefix.Masked().String()
		} else {
			return r, errors.New("请输入 IPv4 或 IPv6 地址或 CIDR")
		}
	}
	if r.Local == "any" {
		r.Local = ""
	}
	if r.Local != "" {
		local, err := (RuleInput{Direction: r.Direction, Protocol: r.Protocol, Port: r.Port, Peer: r.Local, Local: "any"}).Validate()
		if err != nil || (r.Peer != "any" && strings.Contains(r.Peer, ":") != strings.Contains(local.Peer, ":")) {
			return r, errors.New("本机地址无效或与对端地址族不一致")
		}
		r.Local = local.Peer
	}
	return r, nil
}

func (r RuleInput) args() []string {
	args := []string{r.Action, r.Direction, "proto", r.Protocol}
	local := r.Local
	if local == "" {
		local = "any"
	}
	if r.Direction == "out" {
		args = append(args, "from", local, "to", r.Peer, "port", r.Port)
	} else {
		args = append(args, "from", r.Peer, "to", local, "port", r.Port)
	}
	if r.Remark != "" {
		args = append(args, "comment", r.Remark)
	}
	return args
}

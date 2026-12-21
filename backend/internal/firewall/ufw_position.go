package firewall

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type ufwPosition struct {
	Family string
	Rule   RuleInput
}

func (p ufwPosition) field() string {
	value, _ := json.Marshal(p)
	return "ufw-position:" + base64.RawURLEncoding.EncodeToString(value)
}

func decodeUFWPosition(value string) (ufwPosition, error) {
	var p ufwPosition
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, "ufw-position:"))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	rule, err := p.Rule.Validate()
	if err != nil || (p.Family != "v4" && p.Family != "v6") || (ufwFamily(rule) != "both" && ufwFamily(rule) != p.Family) {
		return p, errors.New("UFW 规则位置记录无效")
	}
	p.Rule = rule
	return p, nil
}

// 保留每个 tuple 的槽位，路由规则、应用规则和其他复杂规则也计入位置。
func ufwTuples(data string) []RuleInput {
	var rules []RuleInput
	for _, line := range strings.Split(data, "\n") {
		row, ok := strings.CutPrefix(line, "### tuple ### ")
		if !ok {
			continue
		}
		rules = append(rules, parseUFWTuple(row))
	}
	return rules
}

func parseUFWTuple(row string) RuleInput {
	row, comment, _ := strings.Cut(row, " comment=")
	parts := strings.Fields(row)
	if len(parts) != 7 || parts[4] != "any" {
		return RuleInput{}
	}
	remark, err := hex.DecodeString(strings.TrimSpace(comment))
	if err != nil {
		return RuleInput{}
	}
	from, to := ufwTupleAddress(parts[5]), ufwTupleAddress(parts[3])
	r := RuleInput{Action: parts[0], Protocol: parts[1], Port: parts[2], Direction: parts[6], Peer: from, Local: to, Remark: string(remark)}
	if r.Direction == "out" {
		r.Peer, r.Local = r.Local, r.Peer
	}
	r, err = r.Validate()
	if err != nil {
		return RuleInput{}
	}
	return r
}

func ufwTupleAddress(address string) string {
	if address == "0.0.0.0/0" || address == "::/0" {
		return "any"
	}
	if strings.Contains(address, ":") {
		return strings.TrimSuffix(address, "/128")
	}
	return strings.TrimSuffix(address, "/32")
}

func (m *Manager) ufwPositionRules(ctx context.Context, family string) ([]RuleInput, error) {
	path := "/etc/ufw/user.rules"
	if family == "v6" {
		path = "/etc/ufw/user6.rules"
	}
	out, err := m.run(ctx, "cat", path)
	if err != nil || !strings.Contains(out, "### RULES ###") {
		return nil, errors.New("无法读取 UFW 原始规则顺序")
	}
	return ufwTuples(out), nil
}

func findUFWPosition(rules []RuleInput, target RuleInput) (int, error) {
	pos := 0
	for i, rule := range rules {
		if rule == target {
			if pos > 0 {
				return 0, errors.New("UFW 中存在重复规则，无法唯一定位")
			}
			pos = i + 1
		}
	}
	return pos, nil
}

func (m *Manager) observeUFWPosition(ctx context.Context, key string) (string, error) {
	p, err := decodeUFWPosition(key)
	if err != nil {
		return "", err
	}
	rules, err := m.ufwPositionRules(ctx, p.Family)
	if err != nil {
		return "", err
	}
	pos, err := findUFWPosition(rules, p.Rule)
	return strconv.Itoa(pos), err
}

func (p ufwPosition) args() []string {
	rule := p.Rule
	if ufwFamily(rule) == "both" {
		rule.Peer = "0.0.0.0/0"
		if p.Family == "v6" {
			rule.Peer = "::/0"
		}
	}
	return rule.args()
}

func (p ufwPosition) command(pos int, insert bool) command {
	return command{"@ufw-position", []string{p.field(), strconv.Itoa(pos), strconv.FormatBool(insert)}}
}

func (m *Manager) applyUFWPosition(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("UFW 位置操作无效")
	}
	p, err := decodeUFWPosition(args[0])
	if err != nil {
		return err
	}
	pos, posErr := strconv.Atoi(args[1])
	insert, flagErr := strconv.ParseBool(args[2])
	if posErr != nil || flagErr != nil || pos < 1 {
		return errors.New("UFW 位置操作无效")
	}
	rules, err := m.ufwPositionRules(ctx, p.Family)
	if err != nil {
		return err
	}
	current, err := findUFWPosition(rules, p.Rule)
	if err != nil {
		return err
	}
	core := func(r RuleInput) RuleInput {
		r.Remark = ""
		return r
	}
	for i, existing := range rules {
		if i+1 != current && core(existing) == core(p.Rule) {
			return errors.New("UFW 中出现了相同的规则条件，无法安全变更位置")
		}
	}
	spec := p.args()
	switch {
	case insert && current == 0 && pos <= len(rules)+1:
		if pos <= len(rules) {
			number := pos
			if p.Family == "v6" {
				v4, err := m.ufwPositionRules(ctx, "v4")
				if err != nil {
					return err
				}
				number += len(v4)
			}
			spec = append([]string{"insert", strconv.Itoa(number)}, spec...)
		}
	case !insert && current == pos:
		spec = append([]string{"--force", "delete"}, spec...)
	default:
		return errors.New("UFW 规则位置已改变")
	}
	if _, err := m.run(ctx, "ufw", spec...); err != nil {
		return fmt.Errorf("UFW 未确认规则变更：%w", err)
	}
	return nil
}

func (m *Manager) planUFWPositionChange(ctx context.Context, input Change) ([]step, error) {
	previous, err := input.Previous.Validate()
	if err != nil {
		return nil, err
	}
	var next RuleInput
	if input.Operation == "edit" {
		next, err = input.Rule.Validate()
		if err != nil {
			return nil, err
		}
		next.Peer = ufwTupleAddress(next.Peer)
		next.Local = ufwTupleAddress(next.Local)
		next, err = next.Validate()
		if err != nil {
			return nil, err
		}
		if ufwFamily(previous) != ufwFamily(next) || previous == next {
			return nil, errors.New("规则未变更，或编辑改变了 IP 地址族")
		}
	}
	var deletes, inserts []step
	for _, family := range []string{"v4", "v6"} {
		if ufwFamily(previous) != "both" && ufwFamily(previous) != family {
			continue
		}
		rules, err := m.ufwPositionRules(ctx, family)
		if err != nil {
			return nil, err
		}
		pos, err := findUFWPosition(rules, previous)
		if err != nil {
			return nil, err
		}
		if pos == 0 {
			continue
		}
		old := ufwPosition{family, previous}
		deletes = append(deletes, step{
			Field: old.field(), Before: strconv.Itoa(pos), After: "0",
			Forward: old.command(pos, false), Reverse: old.command(pos, true),
		})
		if input.Operation != "edit" {
			continue
		}
		core := func(r RuleInput) RuleInput { r.Remark = ""; return r }
		if slices.ContainsFunc(slices.Delete(slices.Clone(rules), pos-1, pos), func(r RuleInput) bool { return core(r) == core(next) }) {
			return nil, errors.New("UFW 中已存在相同规则")
		}
		newRule := ufwPosition{family, next}
		if _, err := m.run(ctx, "ufw", append([]string{"--dry-run"}, newRule.args()...)...); err != nil {
			return nil, errors.New("UFW 未通过规则预检")
		}
		inserts = append(inserts, step{
			Field: newRule.field(), Before: "0", After: strconv.Itoa(pos),
			Forward: newRule.command(pos, true), Reverse: newRule.command(pos, false),
		})
	}
	if len(deletes) == 0 {
		return nil, errors.New("UFW 原规则已不存在")
	}
	return append(deletes, inserts...), nil
}

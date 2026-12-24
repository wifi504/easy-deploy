package firewall

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

func displaySavedUFWRules(lines []string) []Rule {
	rules := make([]Rule, 0, len(lines))
	for _, line := range lines {
		rule := Rule{Source: "UFW", Scope: "已保存 · 未生效", Action: "custom", Direction: "in", Description: line}
		if parsed, ok := ufwSimpleRule(line); ok {
			rule.Direction, rule.Action = parsed.Direction, parsed.Action
			rule.Protocol, rule.Port, rule.Peer = parsed.Protocol, parsed.Port, parsed.Peer
			if parsed.Local != "" && parsed.Local != "any" {
				rule.Port = parsed.Local + " " + rule.Port
			}
			rule.Description = parsed.Remark
		} else {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[2] == "out" {
				rule.Direction = "out"
			}
		}
		rules = append(rules, rule)
	}
	return rules
}

var ufwRule = regexp.MustCompile(`^\[\s*[0-9]+\]\s+(.+?)\s{2,}(ALLOW|DENY|REJECT|LIMIT)\s+(IN|OUT)\s+(.+)$`)

func parseUFW(output string) []Rule {
	var rules []Rule
	for _, line := range strings.Split(output, "\n") {
		match := ufwRule.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		direction, endpoint := strings.ToLower(match[3]), match[1]
		peer, comment, _ := strings.Cut(match[4], " # ")
		local := ""
		if direction == "out" {
			if peer != "Anywhere" && peer != "Anywhere (v6)" {
				local = strings.TrimSpace(strings.TrimSuffix(peer, "(v6)"))
			}
			peer = "任意目标"
			value, ipv6 := strings.CutSuffix(endpoint, " (v6)")
			address, service, hasService := strings.Cut(value, " ")
			_, addrErr := netip.ParseAddr(address)
			_, prefixErr := netip.ParsePrefix(address)
			if address == "Anywhere" || addrErr == nil || prefixErr == nil {
				peer, endpoint = address, ""
				if hasService {
					endpoint = service
				}
				if ipv6 {
					peer += " (v6)"
				}
			}
		}
		port, protocol, _ := strings.Cut(endpoint, "/")
		rules = append(rules, Rule{
			Direction: direction, Source: "UFW", Action: strings.ToLower(match[2]),
			Protocol: protocol, Port: port, Peer: peer, Description: comment, ufwLocal: local,
		})
	}
	return rules
}

func parseFirewalld(output string, policies bool) []Rule {
	var rules []Rule
	var blocks [][]string
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			blocks = append(blocks, []string{line})
		} else if len(blocks) != 0 {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], strings.TrimSpace(line))
		}
	}
	for _, block := range blocks {
		rules = append(rules, firewalldBlock(block, policies)...)
	}
	return rules
}

func firewalldBlock(block []string, policy bool) []Rule {
	var rules []Rule
	scope, direction := block[0], "in"
	if policy {
		direction = ""
		for _, line := range block[1:] {
			key, body, _ := strings.Cut(line, ":")
			if containsWord(body, "HOST") {
				switch key {
				case "ingress-zones":
					direction = "out"
				case "egress-zones":
					direction = "in"
				}
			}
		}
		if direction == "" {
			return nil
		}
	}
	rich := false
	for _, value := range block[1:] {
		if rich && strings.HasPrefix(value, "rule ") {
			rules = append(rules, Rule{Direction: direction, Source: "firewalld", Scope: scope, Action: "custom", Description: value})
			continue
		}
		key, body, ok := strings.Cut(value, ":")
		if !ok {
			continue
		}
		body = strings.TrimSpace(body)
		rich = key == "rich rules"
		switch key {
		case "ports", "services":
			for _, item := range strings.Fields(body) {
				port, protocol, _ := strings.Cut(item, "/")
				rules = append(rules, Rule{Direction: direction, Source: "firewalld", Scope: scope, Action: "allow", Port: port, Protocol: protocol})
			}
		case "target":
			if body != "" {
				rules = append(rules, Rule{Direction: direction, Source: "firewalld", Scope: scope, Action: strings.ToLower(body), Description: "默认策略"})
			}
		}
	}
	return rules
}

func containsWord(list, word string) bool {
	for _, field := range strings.Fields(list) {
		if field == word {
			return true
		}
	}
	return false
}

func parseIPTables(output, source string, ipv6 bool) []Rule {
	var rules []Rule
	var filter bool
	declared := map[string]bool{}
	family := "IPv4"
	if ipv6 {
		family = "IPv6"
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "*") {
			filter = line == "*filter"
		}
		if !filter {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		if strings.HasPrefix(parts[0], ":") {
			declared[parts[0][1:]] = true
			direction := hookDirection(strings.ToLower(parts[0][1:]))
			if direction != "" && parts[1] != "ACCEPT" {
				rules = append(rules, Rule{Direction: direction, Source: source, Scope: family, Action: strings.ToLower(parts[1]), Description: "默认策略"})
			}
			continue
		}
		if parts[0] != "-A" {
			continue
		}
		direction := hookDirection(strings.ToLower(parts[1]))
		if direction == "" {
			continue
		}
		rule := Rule{Direction: direction, Source: source, Scope: family + " / " + parts[1], Action: "custom", Description: strings.TrimSpace(strings.Join(parts[2:], " "))}
		if len(parts) == 4 && parts[2] == "-j" && declared[parts[3]] {
			rule.ufwHook = isUFWDispatch(ipv6, parts[1], direction, parts[3])
		}
		peerFlag := "-s"
		if direction == "out" {
			peerFlag = "-d"
		}
		for i := 2; i+1 < len(parts); i++ {
			switch parts[i] {
			case "-p":
				rule.Protocol = parts[i+1]
			case "--dport", "--dports":
				rule.Port = parts[i+1]
			case peerFlag:
				rule.Peer = parts[i+1]
			case "-j":
				rule.Action = verdict(parts[i+1])
			}
		}
		rules = append(rules, rule)
	}
	return rules
}

type nftLocation struct {
	Family string
	Table  string
	Name   string
}

func parseNFT(data []byte) ([]Rule, error) {
	var snapshot struct {
		Entries []struct {
			Chain *struct {
				nftLocation
				Hook   string
				Policy string
				Type   string
			}
			Rule *struct {
				Family  string
				Table   string
				Chain   string
				Comment string
				Expr    []map[string]json.RawMessage
			}
		} `json:"nftables"`
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Entries == nil {
		return nil, fmt.Errorf("缺少 nftables 规则列表")
	}
	chains := make(map[nftLocation]string)
	declared := make(map[nftLocation]bool)
	var rules []Rule
	for _, entry := range snapshot.Entries {
		chain := entry.Chain
		if chain == nil {
			continue
		}
		declared[chain.nftLocation] = true
		if chain.Type != "filter" {
			continue
		}
		direction := hookDirection(chain.Hook)
		if direction == "" {
			continue
		}
		chains[chain.nftLocation] = direction
		if chain.Policy != "" && chain.Policy != "accept" {
			rules = append(rules, Rule{Direction: direction, Source: "nf_tables", Scope: nftScope(chain.nftLocation), Action: chain.Policy, Description: "默认策略"})
		}
	}
	for _, entry := range snapshot.Entries {
		item := entry.Rule
		if item == nil {
			continue
		}
		location := nftLocation{item.Family, item.Table, item.Chain}
		direction := chains[location]
		if direction == "" {
			continue
		}
		rule := Rule{Direction: direction, Source: "nf_tables", Scope: nftScope(location), Action: "custom", Description: item.Comment}
		onlyJump := true
		target := ""
		for _, expression := range item.Expr {
			for key, value := range expression {
				if key != "counter" && key != "jump" {
					onlyJump = false
				}
				switch key {
				case "accept", "drop", "reject":
					rule.Action = verdict(key)
				case "match":
					parseNFTMatch(value, &rule)
				case "jump", "goto":
					var jump struct{ Target string }
					_ = json.Unmarshal(value, &jump)
					if rule.Description == "" {
						rule.Description = "转入自定义链"
						if jump.Target != "" {
							rule.Description += " " + jump.Target
						}
					}
					target = jump.Target
				}
			}
		}
		rule.ufwHook = onlyJump && item.Comment == "" && item.Table == "filter" &&
			(item.Family == "ip" || item.Family == "ip6") && declared[nftLocation{item.Family, item.Table, target}] &&
			isUFWDispatch(item.Family == "ip6", item.Chain, direction, target)
		rules = append(rules, rule)
	}
	return rules, nil
}

func parseNFTMatch(data json.RawMessage, rule *Rule) {
	var match struct {
		Op   string
		Left struct {
			Payload struct{ Protocol, Field string }
		}
		Right json.RawMessage
	}
	if json.Unmarshal(data, &match) != nil || match.Op != "==" {
		return
	}
	value := strings.Trim(string(match.Right), `"`)
	switch match.Left.Payload.Field {
	case "dport":
		rule.Protocol, rule.Port = match.Left.Payload.Protocol, value
	case "saddr":
		if rule.Direction == "in" {
			rule.Peer = value
		}
	case "daddr":
		if rule.Direction == "out" {
			rule.Peer = value
		}
	}
}

func nftScope(location nftLocation) string {
	return location.Family + " / " + location.Table + " / " + location.Name
}

func hookDirection(hook string) string {
	switch hook {
	case "input":
		return "in"
	case "output":
		return "out"
	default:
		return ""
	}
}

func verdict(name string) string {
	switch strings.ToLower(name) {
	case "accept":
		return "allow"
	case "drop", "deny":
		return "deny"
	case "reject":
		return "reject"
	default:
		return "custom"
	}
}

// 只合并 UFW 在标准 filter 基础链中安装的无条件跳转。
func isUFWDispatch(ipv6 bool, chain, direction, target string) bool {
	if chain != strings.ToUpper(direction+"put") {
		return false
	}
	prefix := "ufw-"
	if ipv6 {
		prefix = "ufw6-"
	}
	for _, kind := range []string{"before-logging", "before", "after", "after-logging", "reject", "track"} {
		if target == prefix+kind+"-"+direction+"put" {
			return true
		}
	}
	return false
}

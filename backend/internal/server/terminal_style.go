package server

import (
	"strconv"
	"strings"
)

// terminalStyle 跟踪可以独立恢复的 SGR 属性。控制字符串的内容不参与解析。
type terminalStyle struct {
	mode       byte
	sequence   []byte
	attributes [24]string
}

func (s *terminalStyle) consume(data []byte) {
	for _, b := range data {
		switch s.mode {
		case '[':
			switch {
			case b == 0x1b:
				s.mode = 0x1b
			case b >= 0x40 && b <= 0x7e:
				if b == 'm' && len(s.sequence) <= 128 {
					s.sgr(string(s.sequence))
				}
				s.mode = 0
			case len(s.sequence) <= 128:
				s.sequence = append(s.sequence, b)
			}
		case ']':
			if b == 7 {
				s.mode = 0
			} else if b == 0x1b {
				s.mode = '\\'
			}
		case '\\':
			if b == '\\' || b == 7 {
				s.mode = 0
			} else if b != 0x1b {
				s.mode = ']'
			}
		case 0x1b:
			switch b {
			case '[':
				s.mode = '['
				s.sequence = s.sequence[:0]
			case ']', 'P', 'X', '^', '_':
				s.mode = ']'
			case 'c':
				s.attributes = [24]string{}
				s.mode = 0
			case 0x1b:
			default:
				s.mode = 0
			}
		default:
			if b == 0x1b {
				s.mode = 0x1b
			}
		}
	}
}

func (s *terminalStyle) sgr(params string) {
	for _, b := range params {
		if (b < '0' || b > '9') && b != ':' && b != ';' {
			return
		}
	}
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		first, _, colon := strings.Cut(part, ":")
		code, err := strconv.Atoi(first)
		if err != nil && first != "" {
			continue
		}
		if !colon && (code == 38 || code == 48 || code == 58) && i+1 < len(parts) {
			size := 0
			switch parts[i+1] {
			case "2":
				size = 4
			case "5":
				size = 2
			}
			if size == 0 || i+size >= len(parts) {
				return
			}
			part = strings.Join(parts[i:i+size+1], ";")
			i += size
		}
		s.attribute(code, part)
	}
}

func (s *terminalStyle) attribute(code int, part string) {
	a := &s.attributes
	switch {
	case code == 0:
		*a = [24]string{}
	case code == 1 || code == 2:
		a[code-1] = part
	case code == 22:
		a[0], a[1] = "", ""
	case code == 3 || code == 20 || code == 23:
		a[2] = part
	case code == 4 || code == 21 || code == 24:
		a[3] = part
	case code == 5 || code == 6 || code == 25:
		a[4] = part
	case code == 7 || code == 27:
		a[5] = part
	case code == 8 || code == 28:
		a[6] = part
	case code == 9 || code == 29:
		a[7] = part
	case code >= 10 && code <= 19:
		a[8] = part
	case code == 26 || code == 50:
		a[9] = part
	case (code >= 30 && code <= 39) || (code >= 90 && code <= 97):
		a[10] = part
	case (code >= 40 && code <= 49) || (code >= 100 && code <= 107):
		a[11] = part
	case code == 51 || code == 52 || code == 54:
		a[12] = part
	case code == 53 || code == 55:
		a[13] = part
	case code == 58 || code == 59:
		a[14] = part
	case code >= 60 && code <= 65:
		a[15] = part
	case code >= 73 && code <= 75:
		a[16] = part
	}
}

func (s *terminalStyle) checkpoint() []byte {
	var parts []string
	for _, part := range s.attributes {
		if part != "" {
			parts = append(parts, part)
		}
	}
	var prefix []byte
	if len(parts) != 0 {
		prefix = []byte("\x1b[" + strings.Join(parts, ";") + "m")
	}
	if s.mode == 0x1b {
		return append(prefix, 0x1b)
	}
	if s.mode == '[' && len(s.sequence) <= 128 {
		prefix = append(prefix, 0x1b, '[')
		return append(prefix, s.sequence...)
	}
	return prefix
}

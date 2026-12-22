package hostsettings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMirrorRefreshFailureRestoresDeb822(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sources")
	original := "Types: deb\nURIs: https://example.test/ubuntu\nSuites: noble noble-security\nComponents: main\nSigned-By: /usr/share/keyrings/test.gpg\n"
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	b := packageBackend{name: "APT", refresh: []string{"apt-get", "update"}, globs: []string{path}}
	s := Settings{run: func(_ context.Context, tool string, args ...string) (string, error) {
		if tool != "apt-get" {
			t.Fatalf("unexpected tool %s", tool)
		}
		if strings.Contains(strings.Join(args, " "), "Dir::Etc::sourcelist=") {
			return "", nil
		}
		raw, _ := os.ReadFile(path)
		want := strings.Replace(original, "https://example.test/ubuntu", "https://mirror.test/ubuntu", 1)
		if string(raw) != want {
			t.Fatalf("incorrect staged content: %q", raw)
		}
		return "", errors.New("index unavailable")
	}}
	rows := readRepositories(b)
	if len(rows) != 1 {
		t.Fatalf("repositories = %+v", rows)
	}
	if err := s.changeMirror(t.Context(), b, Action{ID: rows[0].ID, Value: "https://mirror.test/ubuntu"}); err == nil {
		t.Fatal("refresh error was ignored")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != original {
		t.Fatalf("failed to restore original file: %q, %v", raw, err)
	}
}

func TestGrowthPrecheckAndPartialRecovery(t *testing.T) {
	const initial = 16 * mib
	const extra = 4 * mib
	size, blocks := uint64(initial), uint64(initial/4096)
	filesystemFails := true
	extensions := 0
	s := Settings{run: func(_ context.Context, name string, args ...string) (string, error) {
		switch name {
		case "findmnt":
			return `{"filesystems":[{"target":"/data","source":"/dev/mapper/vg-data","fstype":"ext4","size":"16777216","used":"0","maj:min":"253:2","options":"rw,relatime"}]}`, nil
		case "lvs":
			return fmt.Sprintf(`{"report":[{"lv":[{"lv_uuid":"volume","lv_path":"/dev/vg/data","lv_size":"%d","vg_free":"16777216","vg_extent_size":"4194304","lv_kernel_major":"253","lv_kernel_minor":"2","lv_attr":"-wi-ao----","segtype":"linear"}]}]}`, size), nil
		case "dumpe2fs":
			return fmt.Sprintf("Block count: %d\nBlock size: 4096\n", blocks), nil
		case "lvextend":
			extensions++
			size += extra
			return "", nil
		case "resize2fs":
			if filesystemFails {
				return "", errors.New("failed")
			}
			blocks = size / 4096
			return "", nil
		default:
			t.Fatalf("unexpected command %s %v", name, args)
			return "", nil
		}
	}}
	req := Growth{ID: "volume", AddMiB: 1}
	plan, err := s.Preview(t.Context(), req, false)
	if err != nil || plan.Target != initial+extra || plan.Remaining != initial-extra {
		t.Fatalf("unexpected preview %+v, %v", plan, err)
	}
	req.ExpectedBytes, req.ExpectedMount, req.ExpectedTarget = initial, "/wrong", plan.Target
	if _, err = s.grow(t.Context(), req, false); err == nil || extensions != 0 {
		t.Fatal("stale mount passed verification")
	}
	req.ExpectedMount = "/data"
	out, err := s.grow(t.Context(), req, false)
	if err == nil || !out.Partial || extensions != 1 {
		t.Fatalf("result=%+v, extensions=%d, err=%v", out, extensions, err)
	}
	filesystemFails = false
	req.ExpectedBytes = size
	out, err = s.grow(t.Context(), req, true)
	if err != nil || out.Partial || extensions != 1 || blocks != size/4096 {
		t.Fatalf("retry=%+v, extensions=%d, err=%v", out, extensions, err)
	}
}

func TestSectionValueReadsDNSAfterReset(t *testing.T) {
	raw := "[Resolve]\nDNS=\nDNS=1.1.1.1 2606:4700:4700::1111\n"
	want := "1.1.1.1 2606:4700:4700::1111"
	if got := sectionValue(raw, "Resolve", "DNS"); got != want {
		t.Fatalf("configured DNS = %q, want %q", got, want)
	}
}

func TestPackageProxyURLOptionalAuthentication(t *testing.T) {
	address := "http://proxy.example.test:3128"
	plain, err := packageProxyURL(address, "", "")
	if err != nil || plain != address {
		t.Fatalf("plain proxy = %q, %v", plain, err)
	}
	const user, password = "team@ops", "a:b@c /?#%"
	value, err := packageProxyURL(address, user, password)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host != "proxy.example.test:3128" || parsed.User.Username() != user {
		t.Fatal("proxy user or host did not round-trip")
	}
	if got, ok := parsed.User.Password(); !ok || got != password {
		t.Fatal("proxy password did not round-trip")
	}
	for _, args := range [][3]string{
		{address, user, ""}, {address, "", password}, {"", user, password},
		{"http://user:secret@proxy.example.test", "", ""},
	} {
		if _, err := packageProxyURL(args[0], args[1], args[2]); err == nil {
			t.Fatal("accepted an invalid proxy credential combination")
		}
	}
}

func TestClockReadsTimedatedProperties(t *testing.T) {
	s := Settings{run: func(_ context.Context, command string, args ...string) (string, error) {
		if command == "timedatectl" && args[0] == "show" {
			if strings.Join(args, " ") != "show --all" {
				t.Fatalf("unexpected clock property filter: %v", args)
			}
			return "Timezone=Asia/Shanghai\nCanNTP=yes\nNTP=yes\nNTPSynchronized=yes\n", nil
		}
		return "", errors.New("not available")
	}}
	clock := s.Clock(t.Context())
	if clock.Now.IsZero() || !clock.Available || clock.Zone != "Asia/Shanghai" || !clock.CanSync || !clock.Sync || !clock.Synchronized {
		t.Fatalf("incomplete clock settings: %+v", clock)
	}
}

func TestClockRetainsServerDateWhenTimedatectlUnavailable(t *testing.T) {
	s := Settings{run: func(_ context.Context, command string, _ ...string) (string, error) {
		if command == "date" {
			return "2026-12-22T11:35:38+08:00 CST\n", nil
		}
		return "", errors.New("not available")
	}}
	clock := s.Clock(t.Context())
	if clock.Available || clock.Now.Format(time.RFC3339) != "2026-12-22T11:35:38+08:00" || clock.ZoneAbbreviation != "CST" {
		t.Fatalf("server date fallback lost: %+v", clock)
	}
}

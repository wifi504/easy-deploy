package hostsettings

import (
	"context"
	"errors"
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

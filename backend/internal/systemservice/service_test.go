package systemservice

import (
	"errors"
	"testing"
)

func TestProtectedServiceCannotBeMutated(t *testing.T) {
	for _, name := range []string{"easy-deploy.service", "ssh.service", "sshd@session.service", "NetworkManager.service", "ufw.service"} {
		if !ValidName(name) || !isProtected(name) {
			t.Errorf("expected protected unit: %s", name)
		}
		for action := range Actions {
			err := Mutate(t.Context(), Unit{Name: name, Protected: true}, action)
			if !errors.Is(err, ErrReadOnly) {
				t.Errorf("%s %s: expected ErrReadOnly, got %v", action, name, err)
			}
		}
	}
}

func TestJournalCursorCannotInjectEvent(t *testing.T) {
	for _, cursor := range []string{"cursor\r", "cursor\nid: injected", "cursor\x00"} {
		if ValidCursor(cursor) {
			t.Errorf("accepted invalid cursor %q", cursor)
		}
	}
}

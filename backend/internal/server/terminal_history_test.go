package server

import (
	"net/http"
	"net/url"
	"os"
	"testing"
)

func TestTerminalHistoryRestoresStyleAtFrameBoundary(t *testing.T) {
	h, err := openTerminalHistory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.append([]byte("\x1b[1;38;2;240;"))
	h.flush()
	h.append([]byte("120;30;48:5:17mstart\n"))
	h.flush()
	if got := h.frames(2, 1); string(got.Prefix) != "\x1b[1;38;2;240;" {
		t.Fatalf("split CSI prefix lost: %q", got.Prefix)
	}
	position := h.append([]byte("middle\n"))
	h.flush()
	want := "\x1b[1;38;2;240;120;30;48:5:17m"
	got, ok := h.pageAt(position)
	if !ok || string(got.Prefix) != want || string(got.Data) != "middle\n" {
		t.Fatalf("unexpected snapshot: %+v, accepted=%v", got, ok)
	}
	h.append([]byte("\x1b]0;test\x1b[0m\x07more\n"))
	h.flush()
	if got := h.frames(4, 1); string(got.Prefix) != want {
		t.Fatalf("unexpected frame style: %q", got.Prefix)
	}
	h.append([]byte("\x1b[0mend\n"))
	h.flush()
	h.append([]byte("normal\n"))
	h.flush()
	if got := h.page(0); len(got.Prefix) != 0 || string(got.Data) != "normal\n" {
		t.Fatalf("style remains after reset: %+v", got)
	}
}

func TestTerminalHistoryReadsBoundedFrameRanges(t *testing.T) {
	h, err := openTerminalHistory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"one", "two", "three"} {
		h.append([]byte(data))
		h.flush()
	}
	h.append([]byte("pending"))
	for _, test := range []struct {
		first int64
		want  []string
	}{
		{1, []string{"one", "two"}},
		{2, []string{"two", "three"}},
		{3, []string{"three"}},
		{4, nil},
	} {
		got := h.frames(test.first, 2)
		if got.First != test.first || got.Oldest != 1 || got.Next != 4 || got.Gaps || len(got.Frames) != len(test.want) {
			t.Fatalf("start %d: unexpected frames: %+v", test.first, got)
		}
		for index, want := range test.want {
			if string(got.Frames[index]) != want {
				t.Fatalf("start %d index %d: got %q, want %q", test.first, index, got.Frames[index], want)
			}
		}
	}
	for _, raw := range []string{"startFrame=0&frames=1", "startFrame=1&frames=17", "startFrame=1&frames=2&before=2"} {
		query, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		if status, _ := terminalHistoryResponse(h, query); status != http.StatusBadRequest {
			t.Fatalf("%s: status %d", raw, status)
		}
	}
}

func TestTerminalHistoryPages(t *testing.T) {
	dir := t.TempDir()
	h, err := openTerminalHistory(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.append([]byte("first\n"))
	h.flush()
	h.append([]byte("second\n"))
	h.flush()
	h.append([]byte("live\n"))
	recent := h.page(0)
	if string(recent.Data) != "second\nlive\n" || recent.Before != 2 || recent.Gaps {
		t.Fatalf("unexpected recent page: %+v", recent)
	}
	earlier := h.page(recent.Before)
	if string(earlier.Data) != "first\n" || earlier.Before != 0 || earlier.Gaps {
		t.Fatalf("unexpected earlier page: %+v", earlier)
	}
	reopened, err := openTerminalHistory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if recovered := reopened.page(0); string(recovered.Data) != "second\n" || recovered.Before != 2 {
		t.Fatalf("unexpected stored page: %+v", recovered)
	}
}

func TestTerminalHistoryReadsAtOutputPosition(t *testing.T) {
	h, err := openTerminalHistory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.append([]byte("first\n"))
	h.flush()
	position := h.append([]byte("second\n"))
	h.append([]byte("later\n"))
	for range 2 {
		got, ok := h.pageAt(position)
		if !ok || string(got.Data) != "second\n" || got.Before != position.Frame {
			t.Fatalf("unexpected snapshot: %+v, valid=%v", got, ok)
		}
		h.flush()
	}
	got, ok := h.pageAt(terminalHistoryPosition{Frame: position.Frame})
	if !ok || string(got.Data) != "first\n" || got.Before != 0 {
		t.Fatalf("unexpected frame boundary: %+v, valid=%v", got, ok)
	}
	if _, ok := h.pageAt(terminalHistoryPosition{Frame: position.Frame, Offset: 99}); ok {
		t.Fatal("accepted a position past the end of its frame")
	}
}

func TestTerminalHistoryRotatesOldestSegment(t *testing.T) {
	h, err := openTerminalHistory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.limit = 64
	for range terminalFramesPerSegment + 1 {
		h.append([]byte("output"))
		h.flush()
	}
	if _, err := os.Stat(h.segmentPath(1)); !os.IsNotExist(err) {
		t.Fatalf("oldest segment remains: %v", err)
	}
	if got := h.page(0); string(got.Data) != "output" || got.Before != 0 || got.Gaps {
		t.Fatalf("unexpected page after rotation: %+v", got)
	}
	if got := h.frames(1, 16); got.First != terminalFramesPerSegment+1 ||
		got.Oldest != got.First || len(got.Frames) != 1 || string(got.Frames[0]) != "output" {
		t.Fatalf("unexpected retained range after rotation: %+v", got)
	}
}

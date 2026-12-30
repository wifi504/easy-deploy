package server

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestReadDockerExecFramesSeparatesOutput(t *testing.T) {
	var input, output, diagnostics bytes.Buffer
	for _, frame := range []struct {
		kind byte
		data string
	}{{1, "first"}, {2, "warning"}, {1, "second"}} {
		var header [8]byte
		header[0] = frame.kind
		binary.BigEndian.PutUint32(header[4:], uint32(len(frame.data)))
		input.Write(header[:])
		input.WriteString(frame.data)
	}
	if err := readDockerExecFrames(&input, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if output.String() != "firstsecond" || diagnostics.String() != "warning" {
		t.Fatalf("输出 %q，错误流 %q", &output, &diagnostics)
	}
	truncated := bytes.NewReader([]byte{1, 0, 0, 0, 0, 0, 0, 2, 'x'})
	if err := readDockerExecFrames(truncated, io.Discard, io.Discard); !errors.Is(err, io.EOF) {
		t.Fatalf("截断的帧返回 %v", err)
	}
}

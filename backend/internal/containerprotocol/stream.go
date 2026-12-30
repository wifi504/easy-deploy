package containerprotocol

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	Output    byte = 1
	Done      byte = 2
	FrameSize      = 32 << 10
)

type Request struct {
	Args []string
	Size int64
}

type Result struct {
	Code    int
	Message string
}

func WriteFrame(w io.Writer, kind byte, data []byte) error {
	var header [5]byte
	if len(data) > FrameSize {
		return errors.New("容器工具响应帧过大")
	}
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func ReadFrame(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	length := binary.BigEndian.Uint32(header[1:])
	if length > FrameSize {
		return 0, nil, errors.New("容器工具响应帧过大")
	}
	data := make([]byte, length)
	_, err := io.ReadFull(r, data)
	return header[0], data, err
}

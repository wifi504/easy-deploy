package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/wifi504/easy-deploy/backend/internal/containerprotocol"
)

type sessionOutput struct{ io.Writer }

func (w sessionOutput) Write(data []byte) (int, error) {
	var sent int
	for len(data) != 0 {
		length := min(len(data), containerprotocol.FrameSize)
		if err := containerprotocol.WriteFrame(w.Writer, containerprotocol.Output, data[:length]); err != nil {
			return sent, err
		}
		sent += length
		data = data[length:]
	}
	return sent, nil
}

func runSession(input io.Reader, output io.Writer) error {
	reader := bufio.NewReaderSize(input, 64<<10)
	for {
		line, err := reader.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		var request containerprotocol.Request
		if err := json.Unmarshal(line, &request); err != nil || len(request.Args) == 0 || request.Size < 0 {
			return os.ErrInvalid
		}
		body := &io.LimitedReader{R: reader, N: request.Size}
		result := containerprotocol.Result{}
		switch request.Args[0] {
		case "check-tree", "check-path", "stat", "list", "mkdir", "link", "import-file", "export-file":
			err = run(request.Args, body, sessionOutput{output})
		default:
			err = os.ErrInvalid
		}
		if err != nil {
			result.Code = 1
			switch {
			case errors.Is(err, os.ErrNotExist):
				result.Code = 3
			case errors.Is(err, os.ErrExist):
				result.Code = 4
			}
			message := err.Error()
			result.Message = message[:min(len(message), 4096)]
		}
		if _, err := io.Copy(io.Discard, body); err != nil {
			return err
		}
		if body.N != 0 {
			return io.ErrUnexpectedEOF
		}
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err := containerprotocol.WriteFrame(output, containerprotocol.Done, data); err != nil {
			return err
		}
	}
}

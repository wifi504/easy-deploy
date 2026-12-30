package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/containerprotocol"
)

type containerToolSessionKey struct{}

type containerToolSession struct {
	connection      *net.UnixConn
	output          *io.PipeReader
	closeConnection func()
}

func withContainerToolSession(ctx context.Context, id string) (context.Context, func(), error) {
	execID, err := createDockerEngineExec(ctx, id, true, []string{"session"})
	if err != nil {
		markContainerToolFailure(ctx)
		return ctx, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker/exec/"+execID+"/start", strings.NewReader(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return ctx, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	conn, reader, close, err := openDockerEngineStream(request)
	if err != nil {
		markContainerToolFailure(ctx)
		return ctx, nil, err
	}
	output, writer := io.Pipe()
	go func() {
		err := readDockerExecFrames(reader, writer, io.Discard)
		_ = writer.CloseWithError(err)
	}()
	session := &containerToolSession{connection: conn, output: output, closeConnection: close}
	return context.WithValue(ctx, containerToolSessionKey{}, session), session.finish, nil
}

func (s *containerToolSession) finish() {
	timer := time.AfterFunc(2*time.Second, s.abort)
	defer timer.Stop()
	defer s.abort()
	_ = s.connection.CloseWrite()
	_, _ = io.Copy(io.Discard, s.output)
}

func (s *containerToolSession) abort() {
	_ = s.output.Close()
	s.closeConnection()
}

func (s *containerToolSession) command(ctx context.Context, input io.Reader, size int64, output io.Writer, args ...string) error {
	header, err := json.Marshal(containerprotocol.Request{Args: args, Size: size})
	if err != nil {
		return err
	}
	// 文件上传和命令输出使用同一条双向连接。
	sent := make(chan error, 1)
	go func() {
		_, writeErr := s.connection.Write(append(header, '\n'))
		if writeErr == nil && size != 0 {
			_, writeErr = io.CopyN(s.connection, input, size)
		}
		if writeErr != nil {
			s.abort()
		}
		sent <- writeErr
	}()
	for {
		kind, data, err := containerprotocol.ReadFrame(s.output)
		if err != nil {
			s.abort()
			markContainerToolFailure(ctx)
			return errors.Join(err, <-sent)
		}
		switch kind {
		case containerprotocol.Output:
			if _, err := output.Write(data); err != nil {
				s.abort()
				return errors.Join(err, <-sent)
			}
		case containerprotocol.Done:
			if err := <-sent; err != nil {
				markContainerToolFailure(ctx)
				return err
			}
			var result containerprotocol.Result
			if err := json.Unmarshal(data, &result); err != nil {
				markContainerToolFailure(ctx)
				return err
			}
			switch result.Code {
			case 0:
				return nil
			case 3:
				return os.ErrNotExist
			case 4:
				return os.ErrExist
			default:
				markContainerToolFailure(ctx)
				return fmt.Errorf("容器工具执行失败：%s", result.Message)
			}
		default:
			s.abort()
			markContainerToolFailure(ctx)
			return errors.Join(errors.New("容器工具返回了未知的响应"), <-sent)
		}
	}
}

func commandInContainerSession(ctx context.Context, session *containerToolSession, input io.Reader, output io.Writer, args ...string) error {
	var size int64
	if input != nil {
		if len(args) != 5 || args[0] != "import-file" {
			return os.ErrInvalid
		}
		var err error
		size, err = strconv.ParseInt(args[3], 10, 64)
		if err != nil || size < 0 {
			return os.ErrInvalid
		}
	}
	return session.command(ctx, input, size, output, args...)
}

func bufferedContainerSessionCommand(ctx context.Context, session *containerToolSession, input []byte, args ...string) ([]byte, error) {
	var output bytes.Buffer
	err := session.command(ctx, bytes.NewReader(input), int64(len(input)), &output, args...)
	return output.Bytes(), err
}

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

const dockerEngineSocket = "/var/run/docker.sock"

func dockerEngineJSON(ctx context.Context, method, endpoint string, input, result any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+endpoint, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := dockerArchiveClient.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return dockerEngineResponseError(response)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result)
}

func dockerEngineResponseError(response *http.Response) error {
	var data struct{ Message string }
	_ = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&data)
	if data.Message == "" {
		data.Message = response.Status
	}
	return errors.New(data.Message)
}

func readDockerExecFrames(source io.Reader, output, stderr io.Writer) error {
	var header [8]byte
	for {
		_, err := io.ReadFull(source, header[:])
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		size := int64(binary.BigEndian.Uint32(header[4:]))
		switch header[0] {
		case 1:
			_, err = io.CopyN(output, source, size)
		case 2:
			_, err = io.CopyN(stderr, source, size)
		case 3:
			data, readErr := io.ReadAll(io.LimitReader(source, min(size, 8192)))
			return errors.Join(errors.New(strings.TrimSpace(string(data))), readErr)
		default:
			return errors.New("Docker Exec 返回了未知的输出类型")
		}
		if err != nil {
			return err
		}
	}
}

func startDockerEngineExec(ctx context.Context, id string, input []byte, output, stderr io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker/exec/"+id+"/start", strings.NewReader(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if input == nil {
		response, err := dockerArchiveClient.Do(req)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return dockerEngineResponseError(response)
		}
		return readDockerExecFrames(response.Body, output, stderr)
	}
	unix, reader, close, err := openDockerEngineStream(req)
	if err != nil {
		return err
	}
	defer close()
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(unix, bytes.NewReader(input))
		sent <- errors.Join(err, unix.CloseWrite())
	}()
	readErr := readDockerExecFrames(reader, output, stderr)
	if readErr != nil {
		_ = unix.Close()
	}
	return errors.Join(readErr, <-sent)
}

func openDockerEngineStream(req *http.Request) (*net.UnixConn, *bufio.Reader, func(), error) {
	ctx := req.Context()
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", dockerEngineSocket)
	if err != nil {
		return nil, nil, nil, err
	}
	unix := conn.(*net.UnixConn)
	stop := context.AfterFunc(ctx, func() { _ = unix.Close() })
	close := func() { stop(); _ = unix.Close() }
	ok := false
	defer func() {
		if !ok {
			close()
		}
	}()
	if err := req.Write(unix); err != nil {
		return nil, nil, nil, err
	}
	reader := bufio.NewReader(unix)
	response, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, nil, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, nil, nil, dockerEngineResponseError(response)
	}
	ok = true
	return unix, reader, close, nil
}

func createDockerEngineExec(ctx context.Context, containerID string, stdin bool, args []string) (string, error) {
	var exec struct{ ID string }
	err := dockerEngineJSON(ctx, http.MethodPost, "/containers/"+containerID+"/exec", map[string]any{
		"Cmd": append([]string{containerToolPath}, args...), "Env": []string{"GOMEMLIMIT=4MiB"},
		"AttachStdin": stdin, "AttachStdout": true, "AttachStderr": true, "Tty": false,
	}, &exec)
	if err != nil {
		return "", err
	}
	if exec.ID == "" {
		return "", errors.New("Docker Engine 未返回 Exec ID")
	}
	return exec.ID, nil
}

func dockerEngineExec(ctx context.Context, containerID string, input []byte, output, stderr io.Writer, args []string) (int, error) {
	execID, err := createDockerEngineExec(ctx, containerID, input != nil, args)
	if err != nil {
		return -1, err
	}
	if err := startDockerEngineExec(ctx, execID, input, output, stderr); err != nil {
		return -1, err
	}
	var state struct {
		ExitCode int
		Running  bool
	}
	if err := dockerEngineJSON(ctx, http.MethodGet, "/exec/"+execID+"/json", nil, &state); err != nil {
		return -1, err
	}
	if state.Running {
		return -1, fmt.Errorf("Docker Exec %s 尚未退出", execID)
	}
	return state.ExitCode, nil
}

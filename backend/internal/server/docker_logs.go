package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var dockerContainerID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

func exportDockerLogs(c *gin.Context) {
	id := c.Param("id")
	if !dockerContainerID.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "容器 ID 无效"})
		return
	}
	since, sinceErr := time.Parse(time.RFC3339Nano, c.Query("since"))
	until, untilErr := time.Parse(time.RFC3339Nano, c.Query("until"))
	if sinceErr != nil || untilErr != nil || !until.After(since) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择有效的日志日期时间范围"})
		return
	}
	archive, err := os.CreateTemp("", "easy-deploy-container-logs-*.gz")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法创建临时日志文件"})
		return
	}
	defer os.Remove(archive.Name())
	defer archive.Close()

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	writer := gzip.NewWriter(archive)
	cmd := localDocker(ctx, "container", "logs", "--timestamps", "--since", since.Format(time.RFC3339Nano), "--until", until.Format(time.RFC3339Nano), "--", id)
	cmd.Stdout, cmd.Stderr = writer, writer
	runErr := cmd.Run()
	closeErr := writer.Close()
	if runErr != nil || closeErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "读取或压缩容器日志失败"})
		return
	}
	c.Header("Content-Type", "application/gzip")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, "container.log.gz", time.Time{}, archive)
}

func streamDockerLogs(c *gin.Context) {
	id := c.Param("id")
	if !dockerContainerID.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "容器 ID 无效"})
		return
	}
	tail, err := strconv.Atoi(c.DefaultQuery("tail", "250"))
	if err != nil || tail < 1 || tail > 2000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "日志条数必须为 1 到 2000"})
		return
	}
	args := []string{"container", "logs", "--timestamps"}
	since, until := c.Query("since"), c.Query("until")
	if before := c.Query("before"); before != "" {
		boundary, err := time.Parse(time.RFC3339Nano, before)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "日志分页时间无效"})
			return
		}
		until = boundary.Add(-time.Nanosecond).Format(time.RFC3339Nano)
	}
	if since != "" || until != "" {
		start, startErr := time.Parse(time.RFC3339Nano, since)
		end, endErr := time.Parse(time.RFC3339Nano, until)
		if (since != "" && startErr != nil) || endErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "日志日期时间范围无效"})
			return
		}
		if since != "" {
			if end.Before(start) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "日志日期时间范围无效"})
				return
			}
			args = append(args, "--since", since)
		}
		args = append(args, "--until", until)
	}
	if until == "" {
		args = append(args, "--tail", strconv.Itoa(tail))
	}
	follow := c.Query("follow") == "true" && until == ""
	ctx := c.Request.Context()
	var cancel context.CancelFunc
	if follow {
		args = append(args, "--follow")
		ctx, cancel = context.WithCancel(ctx)
	} else {
		ctx, cancel = context.WithTimeout(ctx, 5*time.Minute)
	}
	defer cancel()
	cmd := localDocker(ctx, append(args, "--", id)...)
	output, err := cmd.StdoutPipe()
	if err == nil {
		cmd.Stderr = cmd.Stdout
		err = cmd.Start()
	}
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法启动 Docker 日志读取"})
		return
	}
	lines := make(chan string, 32)
	done := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), 256*1024)
		var page []string
		var count int
		if until != "" {
			page = make([]string, tail)
		}
		for scanner.Scan() {
			if page != nil {
				page[count%tail] = scanner.Text()
				count++
				continue
			}
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				_ = cmd.Wait()
				return
			}
		}
		scanErr := scanner.Err()
		if scanErr != nil {
			_ = cmd.Process.Kill()
		}
		waitErr := cmd.Wait()
		if scanErr != nil {
			waitErr = scanErr
		}
		if page != nil && waitErr == nil {
			for index := max(0, count-tail); index < count; index++ {
				select {
				case lines <- page[index%tail]:
				case <-ctx.Done():
					return
				}
			}
		}
		done <- waitErr
		close(lines)
	}()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("X-Accel-Buffering", "no")
	_, _ = fmt.Fprint(c.Writer, ": connected\n\n")
	c.Writer.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": heartbeat\n\n"); err != nil {
				return
			}
		case line, ok := <-lines:
			if !ok {
				if err := <-done; err != nil {
					c.SSEvent("log-error", "读取 Docker 日志失败")
				}
				c.SSEvent("log-end", "")
				c.Writer.Flush()
				return
			}
			timestamp, message, _ := strings.Cut(line, " ")
			if _, err := time.Parse(time.RFC3339Nano, timestamp); err != nil {
				timestamp, message = "", line
			}
			c.SSEvent("log", map[string]string{"message": message, "timestamp": timestamp})
		}
		c.Writer.Flush()
	}
}

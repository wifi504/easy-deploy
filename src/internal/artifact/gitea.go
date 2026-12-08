package artifact

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"golang.org/x/sync/singleflight"
)

type Client struct {
	HTTP   *http.Client
	group  singleflight.Group
	limits sync.Map
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 25 * time.Second}}
}

type HTTPError struct {
	Status int
	Path   string
}

type TransientError struct {
	Reason string
}

func (e *TransientError) Error() string {
	return e.Reason
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("Gitea 返回 HTTP %d (%s)", e.Status, e.Path)
}
func Temporary(err error) bool {
	var transient *TransientError
	if errors.As(err, &transient) {
		return true
	}
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var n net.Error
	if errors.As(err, &n) {
		var operation *net.OpError
		return n.Timeout() || n.Temporary() || errors.As(err, &operation)
	}
	var h *HTTPError
	return errors.As(err, &h) && (h.Status == 429 || h.Status >= 500)
}
func Base(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Gitea URL 必须为完整 HTTP(S) 地址，不能含用户凭据或查询参数")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
func Seg(s string) string {
	return url.PathEscape(s)
}
func (c *Client) Get(ctx context.Context, conn model.Connection, path string, out any) error {
	key := fmt.Sprintf("json/%s/%d/%s/%x/%s", conn.ID, conn.Revision, conn.URL, sha256.Sum256([]byte(conn.Token)), path)
	ch := c.group.DoChan(key, func() (any, error) {
		callCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		release, err := c.acquire(callCtx, conn)
		if err != nil {
			return nil, err
		}
		defer release()
		req, err := http.NewRequestWithContext(callCtx, "GET", strings.TrimRight(conn.URL, "/")+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "token "+conn.Token)
		req.Header.Set("Accept", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, &HTTPError{resp.StatusCode, path}
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return b, err
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return r.Err
		}
		return json.Unmarshal(r.Val.([]byte), out)
	}
}

func (c *Client) acquire(ctx context.Context, connection model.Connection) (func(), error) {
	key := connection.ID + ":" + connection.URL
	value, _ := c.limits.LoadOrStore(key, make(chan struct{}, 4))
	semaphore := value.(chan struct{})
	select {
	case semaphore <- struct{}{}:
		return func() {
			<-semaphore
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (c *Client) Identity(ctx context.Context, conn model.Connection) (map[string]any, error) {
	var user map[string]any
	err := c.Get(ctx, conn, "/api/v1/user", &user)
	return user, err
}
func (c *Client) Packages(ctx context.Context, conn model.Connection, owner, kind, name string, page int) ([]model.Package, error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{"page": {strconv.Itoa(page)}, "limit": {"50"}}
	if kind != "" {
		q.Set("type", kind)
	}
	if name != "" {
		q.Set("q", name)
	}
	var list []model.Package
	err := c.Get(ctx, conn, "/api/v1/packages/"+Seg(owner)+"?"+q.Encode(), &list)
	if list == nil {
		list = []model.Package{}
	}
	return list, err
}
func (c *Client) Versions(ctx context.Context, conn model.Connection, v model.Service) ([]model.Package, error) {
	var out []model.Package
	for page := 1; page <= 20; page++ {
		list, err := c.Packages(ctx, conn, v.Owner, v.PackageType, v.Package, page)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			if p.Name == v.Package && p.Type == v.PackageType {
				out = append(out, p)
			}
		}
		if len(list) < 50 {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Created.After(out[j].Created)
	})
	return out, nil
}
func (c *Client) Candidate(ctx context.Context, conn model.Connection, v model.Service) (string, error) {
	if v.VersionRule == "fixed" {
		if v.Version == "" {
			return "", errors.New("固定版本不能为空")
		}
		return v.Version, nil
	}
	list, err := c.Versions(ctx, conn, v)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", errors.New("所选包没有可用版本")
	}
	return list[0].Version, nil
}
func (c *Client) Files(ctx context.Context, conn model.Connection, v model.Service, version string) ([]model.PackageFile, error) {
	var list []model.PackageFile
	err := c.Get(ctx, conn, "/api/v1/packages/"+Seg(v.Owner)+"/"+Seg(v.PackageType)+"/"+Seg(v.Package)+"/"+Seg(version)+"/files", &list)
	if list == nil {
		list = []model.PackageFile{}
	}
	return list, err
}
func (c *Client) Download(ctx context.Context, conn model.Connection, v model.Service, version string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(conn.URL, "/")+"/api/packages/"+Seg(v.Owner)+"/generic/"+Seg(v.Package)+"/"+Seg(version)+"/"+Seg(v.File), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+conn.Token)
	client := *c.HTTP
	client.Timeout = 5 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return &HTTPError{resp.StatusCode, "generic download"}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, (512<<20)+1))
	if n > 512<<20 {
		return errors.New("制品超过 512 MiB 限制")
	}
	return err
}

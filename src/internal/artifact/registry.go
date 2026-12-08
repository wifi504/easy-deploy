package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
)

func (c *Client) Digest(ctx context.Context, conn model.Connection, owner, name, tag string) (string, error) {
	key := fmt.Sprintf("registry/%s/%d/%s/%x/%s/%s/%s", conn.ID, conn.Revision, conn.URL, sha256.Sum256([]byte(conn.Token)), owner, name, tag)
	result := c.group.DoChan(key, func() (any, error) {
		requestContext, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		release, err := c.acquire(requestContext, conn)
		if err != nil {
			return "", err
		}
		defer release()
		return c.registryDigest(requestContext, conn, owner, name, tag)
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case response := <-result:
		if response.Err != nil {
			return "", response.Err
		}
		return response.Val.(string), nil
	}
}

func (c *Client) registryDigest(ctx context.Context, conn model.Connection, owner, name, tag string) (string, error) {
	u, err := url.Parse(conn.URL)
	if err != nil {
		return "", err
	}
	endpoint := u.Scheme + "://" + u.Host + "/v2/" + owner + "/" + name + "/manifests/" + url.PathEscape(tag)
	request := func(token string) (*http.Response, error) {
		req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
		if e != nil {
			return nil, e
		}
		req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
		if token == "" {
			req.SetBasicAuth(conn.Username, conn.Token)
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return c.HTTP.Do(req)
	}
	resp, err := request("")
	if err != nil {
		return "", err
	}
	if resp.StatusCode == 401 {
		challenge := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
			return "", &HTTPError{401, "registry"}
		}
		parts := map[string]string{}
		for _, p := range strings.Split(challenge[7:], ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok {
				parts[k] = strings.Trim(v, "\"")
			}
		}
		realm, err := url.Parse(parts["realm"])
		if err != nil || realm.Host != u.Host || realm.Scheme != u.Scheme {
			return "", errors.New("拒绝向其他来源发送 Registry 凭据")
		}
		q := realm.Query()
		q.Set("service", parts["service"])
		q.Set("scope", "repository:"+owner+"/"+name+":pull")
		realm.RawQuery = q.Encode()
		req, _ := http.NewRequestWithContext(ctx, "GET", realm.String(), nil)
		req.SetBasicAuth(conn.Username, conn.Token)
		tokenResp, e := c.HTTP.Do(req)
		if e != nil {
			return "", e
		}
		defer tokenResp.Body.Close()
		if tokenResp.StatusCode != 200 {
			return "", &HTTPError{tokenResp.StatusCode, "registry token"}
		}
		var tok struct {
			Token  string `json:"token"`
			Access string `json:"access_token"`
		}
		if e = json.NewDecoder(io.LimitReader(tokenResp.Body, 1<<20)).Decode(&tok); e != nil {
			return "", e
		}
		if tok.Token == "" {
			tok.Token = tok.Access
		}
		if tok.Token == "" {
			return "", errors.New("Registry 未返回 token")
		}
		resp, err = request(tok.Token)
		if err != nil {
			return "", err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", &HTTPError{resp.StatusCode, "registry manifest"}
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if !strings.HasPrefix(digest, "sha256:") || len(digest) != 71 {
		return "", fmt.Errorf("Registry 未返回有效 digest")
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(digest, "sha256:")); err != nil {
		return "", fmt.Errorf("Registry digest 不是合法 SHA256")
	}
	return digest, nil
}

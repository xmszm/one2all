package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var sharedNet = netip.MustParsePrefix("100.64.0.0/10")

func localIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || sharedNet.Contains(addr)
}

func localName(host string) bool {
	if a, err := netip.ParseAddr(host); err == nil {
		return localIP(a)
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return !strings.Contains(h, ".") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".home.arpa")
}

// Check the resolved address of each HTTP socket, not just the typed host.
// Private DNS can change between lookups. Never send LAN keys through a proxy.
func lanControl(_ context.Context, _, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !localIP(ap.Addr()) {
		return errors.New("HTTP 仅允许连接内网或本机地址")
	}
	return nil
}

var lanTransport = func() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = (&net.Dialer{Timeout: 12 * time.Second, ControlContext: lanControl}).DialContext
	return tr
}()

// Root also accepts a pasted API endpoint. Both listing and generation use
// this same normalized prefix, including any custom gateway path.
func (cfg Config) Root() (string, error) {
	b := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	u, err := url.Parse(b)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(b, "#") || u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("请填写 HTTP 或 HTTPS 地址，不能包含密钥、查询参数或片段")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("接口端口无效")
		}
	}
	if u.Scheme == "http" && !localName(u.Hostname()) {
		return "", errors.New("公网渠道需要 HTTPS；内网请填私有 IP 或本地域名")
	}
	path := u.EscapedPath()
	switch cfg.Protocol {
	case Responses:
		path = strings.TrimSuffix(path, "/responses")
	case Chat:
		path = strings.TrimSuffix(path, "/chat/completions")
	case Messages:
		path = strings.TrimSuffix(path, "/messages")
	case Gemini:
		if i := strings.LastIndex(path, "/models/"); i >= 0 && strings.HasSuffix(b, ":generateContent") {
			path = path[:i]
		}
	default:
		return "", errors.New("未知模型协议")
	}
	b = u.Scheme + "://" + u.Host + strings.TrimSuffix(path, "/models")
	if u.Path == "" {
		if cfg.Protocol == Gemini {
			b += "/v1beta"
		} else {
			b += "/v1"
		}
	}
	return b, nil
}

func (cfg Config) Local() bool {
	u, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	return err == nil && u.Hostname() != "" && localName(u.Hostname())
}

func (c Client) authenticate(req *http.Request) error {
	if strings.ContainsAny(c.Key, "\r\n") {
		return errors.New("API Key 格式错误")
	}
	key := strings.TrimSpace(c.Key)
	if key == "" && !c.Config.Local() {
		return errors.New("请填写 API Key")
	}
	if c.Config.Protocol == Messages {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if key == "" {
		return nil
	}
	switch c.Config.Protocol {
	case Messages:
		req.Header.Set("x-api-key", key)
	case Gemini:
		req.Header.Set("x-goog-api-key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return nil
}

func (c Client) send(req *http.Request, limit int64) ([]byte, error) {
	tr := c.Transport
	if tr == nil && req.URL.Scheme == "http" {
		tr = lanTransport
	}
	client := http.Client{Timeout: 75 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, errors.New("无法连接上游，请检查地址、网络和证书。手机上的 localhost 指手机自身")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return nil, errors.New("上游鉴权失败，请检查 API Key 和访问权限")
	case 429:
		return nil, errors.New("上游限流或额度不足，请稍后重试")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 HTTP %d，请检查协议和接口地址", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("上游响应过大或读取失败")
	}
	return b, nil
}

// Package proxyuri 把各类代理 URI（vless:// vmess:// ss:// trojan:// hysteria2:// 等）
// 解析为 Clash proxy 条目（map[string]any），供订阅导入使用。
package proxyuri

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ParseURI 解析单个代理 URI 为 Clash proxy 条目；不支持的协议返回 error。
func ParseURI(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("空 URI")
	}
	colon := strings.Index(raw, "://")
	if colon <= 0 {
		return nil, fmt.Errorf("非法节点 URI")
	}
	scheme := strings.ToLower(raw[:colon])
	rest := raw[colon+3:]
	switch scheme {
	case "vless":
		return parseVless(rest)
	case "vmess":
		return parseVmess(rest)
	case "ss", "shadowsocks":
		return parseSS(rest)
	case "trojan":
		return parseTrojan(rest)
	case "hysteria2", "hy2":
		return parseHysteria2(rest)
	case "socks5", "socks":
		return parseSocks5(rest)
	case "http", "https":
		entry, err := parseHTTP(rest)
		if err == nil && scheme == "https" {
			entry["tls"] = true
		}
		return entry, err
	default:
		return nil, fmt.Errorf("不支持的协议: %s", scheme)
	}
}

// splitURITail 拆分 userinfo@host:port 与 query/fragment
func splitURITail(rest string) (authority, query, fragment string) {
	rest = strings.TrimPrefix(rest, "//")
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		fragment = rest[i+1:]
		rest = rest[:i]
	}
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		query = rest[i+1:]
		rest = rest[:i]
	}
	return rest, query, fragment
}

// parseHostPort 拆分 host:port
func parseHostPort(authority string) (host string, port int, err error) {
	host, rawPort, err := net.SplitHostPort(authority)
	if err != nil || host == "" || strings.ContainsAny(host, " /?#") {
		return "", 0, fmt.Errorf("服务器地址无效")
	}
	port, err = strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("端口无效")
	}
	return host, port, nil
}

// unescapeName 解码 URI fragment 作为节点名
func unescapeName(fragment string) string {
	if fragment == "" {
		return ""
	}
	if d, err := url.PathUnescape(fragment); err == nil {
		return d
	}
	return fragment
}

// parseQuery 解析 query string 为 map
func parseQuery(q string) map[string]string {
	out := map[string]string{}
	if q == "" {
		return out
	}
	for _, kv := range strings.Split(q, "&") {
		if i := strings.IndexByte(kv, '='); i >= 0 {
			k, _ := url.QueryUnescape(kv[:i])
			v, _ := url.QueryUnescape(kv[i+1:])
			out[k] = v
		} else {
			k, _ := url.QueryUnescape(kv)
			out[k] = ""
		}
	}
	return out
}

// parseVless vless://uuid@host:port?params#name
func parseVless(rest string) (map[string]any, error) {
	authority, query, fragment := splitURITail(rest)
	at := strings.LastIndexByte(authority, '@')
	if at < 0 {
		return nil, fmt.Errorf("vless URI 缺少用户 ID")
	}
	uuid, _ := url.PathUnescape(authority[:at])
	host, port, err := parseHostPort(authority[at+1:])
	if err != nil {
		return nil, err
	}
	p := parseQuery(query)
	if uuid == "" || p["security"] == "reality" && p["pbk"] == "" {
		return nil, fmt.Errorf("vless URI 缺少用户 ID 或 REALITY 公钥")
	}
	entry := map[string]any{
		"type":   "vless",
		"name":   unescapeName(fragment),
		"server": host,
		"port":   port,
		"uuid":   uuid,
	}
	applyCommonParams(entry, p)
	return entry, nil
}

// parseVmess 支持两种形态：
//
//	vmess://base64(JSON)
//	vmess://uuid@host:port?params#name
func parseVmess(rest string) (map[string]any, error) {
	// 形态 2：包含 @
	if authority, _, _ := splitURITail(rest); strings.Contains(authority, "@") {
		authority, query, fragment := splitURITail(rest)
		at := strings.LastIndexByte(authority, '@')
		uuid, _ := url.PathUnescape(authority[:at])
		host, port, err := parseHostPort(authority[at+1:])
		if err != nil {
			return nil, err
		}
		p := parseQuery(query)
		entry := map[string]any{
			"type": "vmess", "name": unescapeName(fragment), "server": host, "port": port,
			"uuid": uuid, "alterId": 0, "cipher": "auto",
		}
		applyCommonParams(entry, p)
		return entry, nil
	}
	// 形态 1：base64(JSON)
	rest = strings.TrimPrefix(rest, "//")
	raw := rest
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		raw = rest[:i]
	}
	decoded, err := decodeBase64(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("vmess JSON 解码失败")
	}
	var v struct {
		V    string  `json:"v"`
		Ps   string  `json:"ps"`
		Add  string  `json:"add"`
		Port integer `json:"port"`
		ID   string  `json:"id"`
		Aid  integer `json:"aid"`
		Scy  string  `json:"scy"`
		Net  string  `json:"net"`
		Type string  `json:"type"`
		Host string  `json:"host"`
		Path string  `json:"path"`
		TLS  string  `json:"tls"`
		SNI  string  `json:"sni"`
		ALPN string  `json:"alpn"`
		FP   string  `json:"fp"`
	}
	if err := json.Unmarshal(decoded, &v); err != nil {
		return nil, fmt.Errorf("vmess JSON 解析失败")
	}
	port, aid := int(v.Port), int(v.Aid)
	if port < 1 || port > 65535 || v.Add == "" || v.ID == "" || aid < 0 {
		return nil, fmt.Errorf("vmess 地址、端口或用户 ID 无效")
	}
	if v.Scy == "" {
		v.Scy = "auto"
	}
	entry := map[string]any{
		"type": "vmess", "name": v.Ps, "server": v.Add, "port": port,
		"uuid": v.ID, "alterId": aid, "cipher": v.Scy,
	}
	if v.Net != "" && v.Net != "tcp" {
		entry["network"] = v.Net
	}
	if v.Net == "ws" {
		ws := map[string]any{"path": v.Path}
		if v.Host != "" {
			ws["headers"] = map[string]any{"Host": v.Host}
		}
		entry["ws-opts"] = ws
	}
	if v.TLS != "" && v.TLS != "none" && v.TLS != "false" {
		entry["tls"] = true
	}
	if v.SNI != "" {
		entry["servername"] = v.SNI
	}
	if v.Net == "grpc" && v.Path != "" {
		entry["grpc-opts"] = map[string]any{"grpc-service-name": v.Path}
	}
	if v.ALPN != "" {
		entry["alpn"] = strings.Split(v.ALPN, ",")
	}
	if v.FP != "" {
		entry["client-fingerprint"] = v.FP
	}
	return entry, nil
}

// parseSS ss://base64(method:password)@host:port#name 或 ss://base64(method:password@host:port)#name
func parseSS(rest string) (map[string]any, error) {
	rest, query, fragment := splitURITail(rest)
	if strings.Contains(rest, "@") {
		rest = strings.TrimSuffix(rest, "/")
	}
	// 去 @ 分隔
	at := strings.LastIndexByte(rest, '@')
	credPart := rest
	hostPart := ""
	if at >= 0 {
		credPart = rest[:at]
		hostPart = rest[at+1:]
	}
	// credPart 可能是 base64(method:password) 或 method:password
	method, password, host, port, err := parseSSCredentials(credPart, hostPart)
	if err != nil {
		return nil, err
	}
	if host == "" {
		return nil, fmt.Errorf("ss URI 缺少 host")
	}
	entry := map[string]any{
		"type": "ss", "name": unescapeName(fragment), "server": host, "port": port,
		"cipher": method, "password": password,
	}
	if plugin := parseQuery(query)["plugin"]; plugin != "" {
		parts := strings.Split(plugin, ";")
		name := parts[0]
		if name == "obfs-local" || name == "simple-obfs" {
			name = "obfs"
		}
		opts := map[string]any{}
		for _, part := range parts[1:] {
			key, value, hasValue := strings.Cut(part, "=")
			switch key {
			case "obfs":
				key = "mode"
			case "obfs-host":
				key = "host"
			}
			if hasValue {
				opts[key] = value
			} else if key != "" {
				opts[key] = true
			}
		}
		entry["plugin"], entry["plugin-opts"] = name, opts
	}
	return entry, nil
}

func parseSSCredentials(credPart, hostPart string) (method, password, host string, port int, err error) {
	// 尝试将 credPart 作为 base64 解码
	credPart, _ = url.PathUnescape(credPart)
	if d, derr := decodeBase64(credPart); derr == nil {
		cred := string(d)
		if at := strings.LastIndexByte(cred, '@'); at >= 0 && hostPart == "" {
			hostPart = cred[at+1:]
			cred = cred[:at]
		}
		if i := strings.IndexByte(cred, ':'); i >= 0 {
			method, password = cred[:i], cred[i+1:]
		} else {
			return "", "", "", 0, fmt.Errorf("ss 凭据格式非法")
		}
	} else {
		if i := strings.IndexByte(credPart, ':'); i >= 0 {
			method, password = credPart[:i], credPart[i+1:]
		} else {
			return "", "", "", 0, fmt.Errorf("ss 凭据格式非法")
		}
	}
	if hostPart != "" {
		host, port, err = parseHostPort(hostPart)
	}
	return method, password, host, port, err
}

// parseTrojan trojan://password@host:port?params#name
func parseTrojan(rest string) (map[string]any, error) {
	authority, query, fragment := splitURITail(rest)
	at := strings.LastIndexByte(authority, '@')
	if at < 0 {
		return nil, fmt.Errorf("trojan URI 缺少 @")
	}
	password, _ := url.PathUnescape(authority[:at])
	host, port, err := parseHostPort(authority[at+1:])
	if err != nil {
		return nil, err
	}
	p := parseQuery(query)
	entry := map[string]any{
		"type": "trojan", "name": unescapeName(fragment), "server": host, "port": port,
		"password": password, "tls": true,
	}
	if p["sni"] != "" {
		entry["servername"] = p["sni"]
	}
	applyCommonParams(entry, p)
	return entry, nil
}

// parseHysteria2 hysteria2://password@host:port?params#name
func parseHysteria2(rest string) (map[string]any, error) {
	authority, query, fragment := splitURITail(rest)
	at := strings.LastIndexByte(authority, '@')
	var password string
	if at >= 0 {
		password, _ = url.PathUnescape(authority[:at])
		authority = authority[at+1:]
	}
	host, port, err := parseHostPort(authority)
	if err != nil {
		return nil, err
	}
	p := parseQuery(query)
	entry := map[string]any{
		"type": "hysteria2", "name": unescapeName(fragment), "server": host, "port": port,
		"password": password,
	}
	if p["sni"] != "" {
		entry["sni"] = p["sni"]
	}
	if p["obfs"] != "" {
		entry["obfs"] = p["obfs"]
	}
	if p["obfs-password"] != "" {
		entry["obfs-password"] = p["obfs-password"]
	}
	if p["insecure"] == "1" || p["insecure"] == "true" {
		entry["skip-cert-verify"] = true
	}
	return entry, nil
}

// parseSocks5 socks5://user:pass@host:port#name
func parseSocks5(rest string) (map[string]any, error) {
	fragment := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		fragment = rest[i+1:]
		rest = rest[:i]
	}
	rest = strings.TrimPrefix(rest, "//")
	at := strings.LastIndexByte(rest, '@')
	entry := map[string]any{"type": "socks5", "name": unescapeName(fragment)}
	if at >= 0 {
		cred := rest[:at]
		rest = rest[at+1:]
		if i := strings.IndexByte(cred, ':'); i >= 0 {
			entry["username"], _ = url.PathUnescape(cred[:i])
			entry["password"], _ = url.PathUnescape(cred[i+1:])
		}
	}
	host, port, err := parseHostPort(rest)
	if err != nil {
		return nil, err
	}
	entry["server"] = host
	entry["port"] = port
	return entry, nil
}

// parseHTTP http://user:pass@host:port#name
func parseHTTP(rest string) (map[string]any, error) {
	entry, err := parseSocks5(rest)
	if err != nil {
		return nil, err
	}
	entry["type"] = "http"
	return entry, nil
}

// applyCommonParams 应用 vless/trojan 常见参数
func applyCommonParams(entry map[string]any, p map[string]string) {
	if p["type"] != "" {
		entry["network"] = p["type"]
	}
	if p["security"] == "tls" || p["security"] == "reality" || p["security"] == "xtls" {
		entry["tls"] = true
	}

	if p["security"] == "reality" {
		opts := map[string]any{"public-key": p["pbk"], "short-id": p["sid"]}
		entry["reality-opts"] = opts
		if p["fp"] == "" {
			entry["client-fingerprint"] = "chrome"
		}
	}
	if p["sni"] != "" {
		entry["servername"] = p["sni"]
	}
	if p["alpn"] != "" {
		entry["alpn"] = strings.Split(p["alpn"], ",")
	}
	if p["fp"] != "" {
		entry["client-fingerprint"] = p["fp"]
	}
	if p["flow"] != "" {
		entry["flow"] = p["flow"]
	}
	if p["insecure"] == "1" || p["insecure"] == "true" {
		entry["skip-cert-verify"] = true
	}
	if p["type"] == "ws" {
		ws := map[string]any{}
		if p["path"] != "" {
			ws["path"] = p["path"]
		}
		if p["host"] != "" {
			ws["headers"] = map[string]any{"Host": p["host"]}
		}
		entry["ws-opts"] = ws
	}
	if p["type"] == "grpc" {
		grpc := map[string]any{}
		if p["serviceName"] != "" {
			grpc["grpc-service-name"] = p["serviceName"]
		}
		entry["grpc-opts"] = grpc
	}
	if p["type"] == "http" {
		h := map[string]any{}
		if p["path"] != "" {
			h["path"] = []string{p["path"]}
		}
		if p["host"] != "" {
			h["headers"] = map[string]any{"Host": []string{p["host"]}}
		}
		entry["http-opts"] = h
	}
}

type integer int

func (i *integer) UnmarshalJSON(data []byte) error {
	var text string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
	} else {
		text = string(data)
	}
	if text == "" || text == "null" {
		return nil
	}
	n, err := strconv.Atoi(text)
	*i = integer(n)
	return err
}

func decodeBase64(value string) ([]byte, error) {
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if data, err := encoding.DecodeString(value); err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("Base64 编码无效")
}

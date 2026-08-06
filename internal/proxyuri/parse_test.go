package proxyuri

import "testing"

func TestParseVless(t *testing.T) {
	raw := "vless://fb00d65a-aa70-4985-b2bc-6b48009d376c@cfyes.example.top:443?type=ws&encryption=none&host=jp.example.xyz&path=%2Fliangxin%2Fjp1&security=tls&fp=safari&sni=jp.example.xyz#%E8%8A%82%E7%82%B91"
	e, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if e["type"] != "vless" || e["server"] != "cfyes.example.top" || e["port"] != 443 {
		t.Fatalf("基础字段错误: %+v", e)
	}
	if e["uuid"] != "fb00d65a-aa70-4985-b2bc-6b48009d376c" {
		t.Fatalf("uuid 错误")
	}
	if e["tls"] != true || e["servername"] != "jp.example.xyz" {
		t.Fatalf("tls/servername 错误: %+v", e)
	}
	if e["network"] != "ws" {
		t.Fatalf("network 应为 ws")
	}
	ws, ok := e["ws-opts"].(map[string]any)
	if !ok || ws["path"] != "/liangxin/jp1" {
		t.Fatalf("ws-opts 错误: %+v", e["ws-opts"])
	}
	if e["name"] != "节点1" {
		t.Fatalf("name 解码错误: %v", e["name"])
	}
}

func TestParseVmessJSON(t *testing.T) {
	// vmess:// base64(JSON)
	json := `{"v":"2","ps":"测试vmess","add":"1.2.3.4","port":"443","id":"abc-123","aid":"0","scy":"auto","net":"ws","type":"none","host":"h.example.com","path":"/ws","tls":"tls","sni":"h.example.com","fp":"chrome"}`
	raw := "vmess://" + b64(json)
	e, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if e["type"] != "vmess" || e["server"] != "1.2.3.4" || e["port"] != 443 {
		t.Fatalf("基础字段错误: %+v", e)
	}
	if e["uuid"] != "abc-123" || e["alterId"] != 0 {
		t.Fatalf("uuid/alterId 错误: %+v", e)
	}
	if e["tls"] != true || e["servername"] != "h.example.com" {
		t.Fatalf("tls 错误: %+v", e)
	}
	if e["name"] != "测试vmess" {
		t.Fatalf("name 错误: %v", e["name"])
	}
}

func TestParseSS(t *testing.T) {
	// ss://base64(method:password)@host:port#name
	raw := "ss://" + b64("aes-256-gcm:secret123") + "@1.2.3.4:8388#ss节点"
	e, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if e["type"] != "ss" || e["server"] != "1.2.3.4" || e["port"] != 8388 {
		t.Fatalf("ss 基础字段错误: %+v", e)
	}
	if e["cipher"] != "aes-256-gcm" || e["password"] != "secret123" {
		t.Fatalf("ss 凭据错误: %+v", e)
	}
	if e["name"] != "ss节点" {
		t.Fatalf("name 错误: %v", e["name"])
	}
}

func TestParseTrojan(t *testing.T) {
	raw := "trojan://pw123@1.2.3.4:443?sni=t.example.com#trojan节点"
	e, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if e["type"] != "trojan" || e["password"] != "pw123" || e["servername"] != "t.example.com" {
		t.Fatalf("trojan 字段错误: %+v", e)
	}
	if e["tls"] != true {
		t.Fatalf("trojan 默认 tls 应为 true")
	}
}

func TestParseHysteria2(t *testing.T) {
	raw := "hysteria2://hy2pass@1.2.3.4:443?sni=h.example.com&insecure=1#hy2节点"
	e, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("ParseURI: %v", err)
	}
	if e["type"] != "hysteria2" || e["password"] != "hy2pass" {
		t.Fatalf("hy2 字段错误: %+v", e)
	}
	if e["skip-cert-verify"] != true {
		t.Fatalf("insecure 应映射 skip-cert-verify")
	}
}

func TestParseUnsupported(t *testing.T) {
	if _, err := ParseURI("ftp://x@1.2.3.4:21"); err == nil {
		t.Fatal("不支持协议应报错")
	}
}

func b64(s string) string {
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out []byte
	for i := 0; i < len(s); i += 3 {
		var b1, b2, b3 = s[i], byte(0), byte(0)
		if i+1 < len(s) {
			b2 = s[i+1]
		}
		if i+2 < len(s) {
			b3 = s[i+2]
		}
		o1 := b1 >> 2
		o2 := (b1&0x03)<<4 | b2>>4
		o3 := (b2&0x0f)<<2 | b3>>6
		o4 := b3 & 0x3f
		out = append(out, chars[o1], chars[o2])
		if i+1 < len(s) {
			out = append(out, chars[o3])
		} else {
			out = append(out, '=')
		}
		if i+2 < len(s) {
			out = append(out, chars[o4])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

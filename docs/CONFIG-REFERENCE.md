# 内网代理聚合网关 · config.yaml 配置参考

> 所有字段均有默认值，`config.yaml` 缺失的字段自动回退默认。配置修改后需重启服务生效（规则类变更可在管理后台热重载）。

```yaml
server:
    listen: "0.0.0.0" # Web 监听地址；生产环境保持 0.0.0.0，调试可改 127.0.0.1
    web_port: 80 # Web 端口（员工端 / 管理端共用）
    https_enabled: false # 是否启用 HTTPS（需先 gateway.exe -gencert 或自备证书）
    cert_file: "data/cert.pem"
    key_file: "data/key.pem"

proxy:
    port: 7890 # 代理内核监听端口（员工系统代理指向 网关IP:此端口）
    controller_addr: "127.0.0.1:9090" # 内核外部控制器地址（仅本机，勿对外）
    controller_secret: "change-me" # 控制器密钥，生产环境务必更换

data_dir: "data" # 数据目录（SQLite、内核缓存、日志、证书）

admin:
    initial_username: "admin" # 首次启动创建初始管理员（admins 表为空时）
    initial_password: "admin123" # 初始密码，登录后请立即修改

balancer:
    alpha: 0.40 # 评分权重 α（带宽权重项，越大越偏向高带宽节点）
    beta: 0.35 # 评分权重 β（延迟惩罚项，越大越惩罚高延迟）
    gamma: 0.25 # 评分权重 γ（连接数惩罚项，越大越均衡负载）
    switch_cooldown_seconds: 30 # 员工手动切换节点冷却（秒）

health:
    interval_seconds: 10 # 健康检查/出口探测周期（秒）
    timeout_seconds: 5 # 探测超时（秒）
    fail_threshold: 3 # 连续失败剔除阈值（次）
    health_url: "http://www.gstatic.com/generate_204" # 健康检查目标，与内核 url-test 对齐
    probe_targets: # 出口 IP 探测目标（多目标轮换，返回纯 IP 或 JSON）
        - "https://api.ipify.org?format=json"
        - "https://ifconfig.me/ip"
        - "https://ipinfo.io/ip"
    test_targets: # 员工端「连通性测试」目标
        - "https://www.google.com"
        - "https://github.com"
        - "https://www.youtube.com"

subscription:
    auto_update_minutes: 360 # 订阅自动更新间隔（分钟）

session:
    expire_hours: 24 # 会话过期回收（小时）

log:
    level: "info" # 日志级别：debug / info / warn / error
    retention_days: 30 # 日志保留天数
```

## 关键字段说明

### balancer 权重（α/β/γ）

评分公式：`score = α·weight − β·lat_norm − γ·conn_norm`

- `weight` 来自节点带宽权重（订阅节点通常为 1）
- `lat_norm` = 延迟 / 最大延迟（归一化 0~1）
- `conn_norm` = 当前连接数 / 最大连接数（归一化 0~1）
- 三者之和必须为 1（默认 0.40/0.35/0.25）
- 调大 α：更激进选择高带宽节点；调大 β：更优先低延迟；调大 γ：更均衡负载

### health_url 选择

- 必须能被所有候选节点访问，否则节点会被误判离线。
- 默认 `http://www.gstatic.com/generate_204`（Google 边缘节点，全球普遍可达）。
- 若某些订阅节点在该目标不可达，可换 `http://www.apple.com` 等其它通用目标。

### controller_secret

- 保护内核外部控制器（127.0.0.1:9090）的访问密钥。
- 仅本机进程使用，但建议更换默认值，避免本机其它进程探测。

## 修改生效方式

| 字段类别                                                         | 生效方式                                            |
| ---------------------------------------------------------------- | --------------------------------------------------- |
| server / proxy / data_dir / admin / subscription / session / log | 修改后**重启服务**                                  |
| balancer / health / 规则                                         | 可在管理后台「系统设置 / 规则管理」在线修改并热重载 |

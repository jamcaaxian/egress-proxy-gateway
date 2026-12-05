# config.yaml 配置参考

完整字段与安全默认值见 [配置样例](../config.yaml.example)。程序拒绝未知的 YAML 字段，证书、密钥和数据目录的相对路径按配置文件所在目录解析。

| 字段 | 含义 |
| --- | --- |
| `server.listen`、`web_port` | Web 监听地址和端口。非回环监听需要 HTTPS。 |
| `server.admin_cidrs` | 可以访问管理页和管理 API 的客户端来源网段。 |
| `server.trusted_proxy_cidrs` | 可信即时反向代理的地址范围。该代理须覆盖传入的转发头。 |
| `server.cert_names` | 本机证书另外包含的 DNS 名称或 IP。 |
| `proxy.listen`、`port` | 混合代理监听地址和端口。 |
| `proxy.client_cidrs` | 员工代理的来源地址范围。监听非回环地址时必填。 |
| `proxy.public_address` | 网页和下载脚本显示的代理地址。通配监听时必填。 |
| `proxy.direct_cidrs` | 允许通过网关直连的内部目的网段。 |
| `proxy.allow_udp` | 开放 SOCKS5 UDP。数据报须来自有活动 SOCKS5 控制连接的客户端。 |
| `proxy.username`、`password` | 可选的代理身份验证。密码也可由 `EGRESS_GATEWAY_PROXY_PASSWORD` 提供。 |
| `outbound.private_cidrs` | 允许服务端访问的可信私网订阅、上游节点或探测目标地址。 |
| `outbound.subscription_hosts` | 可选的精确订阅主机白名单，每次重定向也须符合该白名单。 |
| `outbound.allow_http` | 允许明文的订阅和探测地址。HTTPS 请求保持 HTTPS。 |
| `session.admin_expire_hours` | 管理员会话期限，范围 1 到 24 小时。 |
| `session.expire_hours` | 员工粘性会话的空闲有效期。 |

## 健康检查与分配

`health.health_url` 是经上游节点访问的健康检查目标。默认 URL 期望收到 HTTP 204，自定义目标需要成功的 HTTP 状态。出口探测单独运行，其失败不会把节点判为离线。手动测速在后台调度，结果随节点状态刷新。

评分使用节点权重、候选池的最大延迟，以及活跃连接与员工分配共同计算的负载。没有可用节点时，`GLOBAL` 和 `REJECT` 拒绝请求，`DIRECT` 明确启用允许范围内的直连。

## 更改生效时机

系统设置页面的有效变更会保存并生效。调度器在下一次执行时使用新配置的间隔。订阅自身的自动更新档位为 0 时跟随全局间隔。

修改监听地址、TLS、文件路径、网络访问范围或管理员会话期限后重启服务。首次启动或执行 `-reset-admin` 时可以用 `EGRESS_GATEWAY_ADMIN_PASSWORD` 提供初始化密码。旧版数据库里的普通系统设置会覆盖 YAML 默认值。

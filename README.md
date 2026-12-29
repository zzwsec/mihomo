# Mihomo + Tsubasa

本项目基于 [Mihomo 官方版](https://github.com/MetaCubeX/mihomo) 二次开发，新增 [Tsubasa](https://github.com/AFK-in-RL/tsubasa) 客户端支持。

## 客户端配置示例

将 `server`、`port` 和 `password` 替换为服务端的地址、端口和密码。

```yaml
proxies:
  - name: Tsubasa
    type: tsubasa
    server: 192.0.2.1
    port: 15300
    password: "your-password"
    transport: udp
    udp: true
    streams: true
    paths: 4
    fec: true
    harq: true
    obfs: tls
```

# qbb-grabber

亲宝宝（涂鸦方案）摄像头的**局域网 P2P 独立客户端** —— 不依赖手机 App、不走云 API、不走 TURN。

自己完成 TCP 6668 协商 → 302 信令 → ICE → KCP → AES 解密 → H.265 还原，输出裸 HEVC 到 TCP，接 go2rtc / ffmpeg 即可转 RTSP。

## 它解决什么问题

涂鸦方案的摄像头只提供私有 P2P 协议，官方 App 是唯一客户端。这个工具让你在没有 App 的情况下直接取流：

- **不依赖 App 运行** —— 不需要模拟器、不需要 hook、不需要抓包
- **不走云 API 拿流** —— 只用地一次的设备凭据查询
- **不走 TURN 中转** —— 媒体全程局域网直连
- **延迟低** —— 建流约 200ms

## 协议链路

```
TCP 6668（Tuya 3.5 "6699" 帧，AES-GCM）
  ├ cmd 3/4/5   nonce 交换，用 localKey 派生会话密钥
  └ cmd 32      302 信令（offer/answer），拿到 a=aes-key

UDP
  ├ STUN Binding 双向（USERNAME / MESSAGE-INTEGRITY / FINGERPRINT）
  ├ KCP conv 0   登录 + 6 条启动消息
  └ KCP conv 1/2 媒体流

媒体
  ├ KCP 段 data = IV(16) + AES-128-CBC（answer 的 aes-key）
  ├ 找 00 00 00 0a → RTP 载荷
  └ HEVC FU-A 重组 → Annex-B
```

**五个关键细节**（每一个都踩过坑）：

| 细节 | 错误的后果 |
|---|---|
| **GCM IV 必须是 UUID 的 ASCII 前 12 字符** | 设备回 ACK 后静默丢弃 |
| **candidate 必须紧跟在 offer 之后发** | 设备回空 candidate 然后 disconnect |
| **ICE token 必须是 `stun:192.0.2.1:3478`** | 设备 gather 不到 candidate |
| **`preconnect: true`** | 同上 |
| **KCP `len` 已排除 20 字节 HMAC** | 参数集全被截断，只能解出第一行 |

## 用法

```bash
go build -o qbb-grabber .

./qbb-grabber \
  --mac  AA:BB:CC:DD:EE:FF \
  --dev-id    <device-id> \
  --local-key <local-key> \
  --password  <p2p-password> \
  --port      5080 \
  --clarity   8            # 8=4K  4=1080p  2=720p
```

输出 `TCP :5080` 的裸 HEVC Annex-B。

### 参数从哪来

见 [CREDENTIALS.md](CREDENTIALS.md)。三个必需参数：

| 参数 | 本地可读 | 说明 |
|---|---|---|
| `dev-id` | ✅ 明文 | `shared_prefs/ipc_sharePreference.xml` |
| `password` | ✅ 明文 | 同一个文件 |
| `local-key` | ❌ 加密 | 需要云 API 或 hook（详见文档） |

### 自动发现 IP

`--mac` 会直接读 macOS 内核 ARP 表（`golang.org/x/net/route`）找当前 IP，DHCP 换地址不用改配置。

> 注：不用外部 `arp` 命令——实测从 Go 调用会返回空输出。

## 接入 RTSP

配合 [go2rtc](https://github.com/AlexxIT/go2rtc)：

```yaml
streams:
  qbb: "exec:ffmpeg -f hevc -i tcp://127.0.0.1:5080 -c:v h264_videotoolbox -b:v 12M -f mpegts -"
```

然后 `rtsp://127.0.0.1:18554/qbb`。

## 依赖

`lan/` 目录来自 [thekoma/aventproxy](https://github.com/thekoma/aventproxy) 的 `avent-webrtc-bridge/pkg/lan`（MIT）。协议逻辑是经过验证的参考实现。

## License

MIT

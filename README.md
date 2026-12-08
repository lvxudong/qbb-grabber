# qbb-grabber

涂鸦方案摄像头（亲宝宝）的局域网 P2P 客户端。不依赖手机 App，不走云端，不走 TURN。

程序自己完成 TCP 6668 协商、302 信令、ICE 连通、KCP 会话和媒体解密，输出裸 HEVC 到 TCP 端口，可交给 go2rtc 或 ffmpeg 转成 RTSP。

## 协议

```
TCP 6668  Tuya 3.5 帧（AES-GCM）
  cmd 3/4/5   nonce 交换，用 localKey 派生会话密钥
  cmd 32      302 信令，返回 offer/answer，answer 里带 a=aes-key

UDP
  STUN Binding 双向（USERNAME / MESSAGE-INTEGRITY / FINGERPRINT）
  KCP conv 0    登录和 6 条启动消息
  KCP conv 1/2  媒体流

媒体
  KCP 段 data = IV(16) + AES-128-CBC，密钥是 answer 的 aes-key
  找 00 00 00 0a 之后是 RTP 载荷
  HEVC FU-A 重组得到 Annex-B
```

实现中有五处容易出错的地方：

- GCM IV 必须是 UUID 的 ASCII 前 12 字符，随机字节会被设备丢弃
- candidate 要紧跟在 offer 之后发送，等 answer 之后再发会失败
- ICE token 不能为空，用 `stun:192.0.2.1:3478`
- offer 的 msg 里要有 `preconnect: true`
- KCP 头的 len 字段已经排除了 20 字节 HMAC，不要再切

## 使用

```bash
go build -o qbb-grabber .

./qbb-grabber \
  --mac       AA:BB:CC:DD:EE:FF \
  --dev-id    <device-id> \
  --local-key <local-key> \
  --password  <p2p-password> \
  --uid       <account-uid> \
  --port      5080 \
  --clarity   8
```

`--uid` 是账号 UID。2026-12 的固件更新后设备会校验这个字段，不填会卡在「等 answer」超时。

`--clarity` 只接受 8（3840x2160）、4（1920x1080）、2（1280x720），其他值会直接报错退出。

输出是 TCP 5080 上的裸 HEVC Annex-B 流。

### 参数

三个必需参数见 [CREDENTIALS.md](CREDENTIALS.md)。

也支持从环境变量读取，避免凭据出现在 `ps` 输出和 shell 历史里：

```bash
export QBB_DEV_ID=<device-id>
export QBB_LOCAL_KEY=<local-key>
export QBB_PASSWORD=<p2p-password>
./qbb-grabber --mac AA:BB:CC:DD:EE:FF
```

### IP 自动发现

`--mac` 会读系统 ARP 表找当前 IP，DHCP 换地址后不用改配置。找不到时用 `--ip`。

## 接入 RTSP

```yaml
streams:
  qbb: "exec:ffmpeg -f hevc -i tcp://127.0.0.1:5080 -c:v h264_videotoolbox -b:v 12M -f mpegts -"
```

## 平台

目前只在 macOS 和 Linux 上编译。IP 自动发现按平台分别实现（`discover_darwin.go` / `discover_linux.go`），其他平台需要自己补一个 `findIPByMAC`。

## 安全

默认只监听 127.0.0.1。如果局域网里其它设备也要取流，用 `--listen 0.0.0.0` 显式开放，注意程序本身没有鉴权。

## 依赖

`lan/` 目录来自 [thekoma/aventproxy](https://github.com/thekoma/aventproxy) 的 `avent-webrtc-bridge/pkg/lan`。

## License

MIT

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xudonlyu/qbb-grabber/lan"
)

type hub struct {
	mu      sync.Mutex
	clients []net.Conn
	hist    []byte // 从 VPS 起的连续码流，用于新客户端同步
}

func (h *hub) add(c net.Conn) {
	h.mu.Lock()
	h.clients = append(h.clients, c)
	n := len(h.clients)
	pre := h.hist
	h.mu.Unlock()
	log.Printf("客户端接入 %s（共 %d）", c.RemoteAddr(), n)
	if len(pre) > 0 {
		c.Write(pre)
		log.Printf("  补发参数集+关键帧 %d 字节", len(pre))
	}
}

// resetHist 从 VPS 开始重开历史缓冲（VPS/SPS/PPS + IDR + 后续帧，POC 连续）
func (h *hub) resetHist(b []byte) {
	h.mu.Lock()
	h.hist = append([]byte{}, b...)
	h.mu.Unlock()
}

func (h *hub) appendHist(b []byte) {
	h.mu.Lock()
	if h.hist != nil {
		h.hist = append(h.hist, b...)
		if len(h.hist) > 8*1024*1024 {
			h.hist = nil
		}
	}
	h.mu.Unlock()
}

func (h *hub) send(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	alive := h.clients[:0]
	for _, c := range h.clients {
		if _, err := c.Write(b); err != nil {
			c.Close()
			continue
		}
		alive = append(alive, c)
	}
	h.clients = alive
}

func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

type fuAssembler struct {
	buf  []byte
	busy bool
}

func (f *fuAssembler) feed(rtp []byte) [][]byte {
	if len(rtp) < 3 {
		return nil
	}
	t := (rtp[0] >> 1) & 0x3F
	if t != 49 {
		return [][]byte{rtp}
	}
	fu := rtp[2]
	start := fu&0x80 != 0
	end := fu&0x40 != 0
	ft := fu & 0x3F
	hdr := []byte{(rtp[0] & 0x81) | (ft << 1), rtp[1]}
	if start {
		f.buf = append([]byte{}, hdr...)
		f.buf = append(f.buf, rtp[3:]...)
		f.busy = true
	} else if f.busy {
		f.buf = append(f.buf, rtp[3:]...)
	}
	if end && f.busy {
		out := f.buf
		f.buf = nil
		f.busy = false
		return [][]byte{out}
	}
	return nil
}

func discoverCamera(mac string) string {
	for i := 0; i < 3; i++ {
		if ip := FindIPByMAC(mac); ip != "" {
			return ip
		}
		if i < 2 {
			time.Sleep(time.Second)
		}
	}
	return ""
}

func main() {
	ip := flag.String("ip", "", "摄像头 IP（--mac 找不到时的兜底）")
	devID := flag.String("dev-id", "", "设备 ID（必填）")
	localKey := flag.String("local-key", "", "localKey（必填）")
	password := flag.String("password", "", "P2P 密码（必填）")
	uid := flag.String("uid", "", "账号 uid（可选，实测不校验）")
	port := flag.Int("port", 5080, "TCP 输出端口")
	outFile := flag.String("out", "", "可选：同时写文件")
	clarity := flag.Uint("clarity", 4, "清晰度 2=720p 4=1080p")
	mac := flag.String("mac", "", "摄像头 MAC（用于自动发现 IP，留空则用 --ip）")
	flag.Parse()
	if *devID == "" || *localKey == "" || *password == "" {
		log.Fatalf("必须提供 --dev-id / --local-key / --password")
	}
	if *ip == "" && *mac == "" {
		log.Fatalf("必须提供 --mac 或 --ip")
	}

	l, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", *port))
	if err != nil {
		log.Fatalf("监听失败: %v", err)
	}
	log.Printf("TCP 输出: 0.0.0.0:%d", *port)

	h := &hub{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			h.add(c)
		}
	}()

	var f *os.File
	if *outFile != "" {
		f, _ = os.Create(*outFile)
	}

	fa := &fuAssembler{}
	var frames int64
	var lastFrame int64 = time.Now().UnixNano()

	// 看门狗：30 秒无帧就退出，让 launchd 重启（会话可能已死但流卡住）
	go func() {
		for range time.Tick(5 * time.Second) {
			if time.Since(time.Unix(0, atomic.LoadInt64(&lastFrame))) > 30*time.Second {
				log.Printf("看门狗：30 秒无帧，退出重连")
				os.Exit(1)
			}
		}
	}()

	// 启动时自动发现摄像头 IP（DHCP 会换地址）
	if *mac != "" {
		if found := discoverCamera(*mac); found != "" {
			if found != *ip {
				log.Printf("自动发现摄像头: %s（原配置 %s）", found, *ip)
			}
			*ip = found
		} else {
			log.Printf("自动发现失败，使用配置的 %s", *ip)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cli := lan.NewClient(lan.ClientConfig{
		DeviceID: *devID,
		LocalKey: *localKey,
		Password: *password,
		UID:      *uid,
		IP:       *ip,
		Clarity:  uint32(*clarity),
		OnVideo: func(v *lan.VideoFrame) {
			for _, nal := range fa.feed(v.NAL) {
				pkt := make([]byte, 0, 4+len(nal))
				pkt = append(pkt, 0, 0, 0, 1)
				pkt = append(pkt, nal...)
				h.send(pkt)
				if len(nal) >= 2 {
					t := (nal[0] >> 1) & 0x3F
					if t == 32 {
						h.resetHist(pkt) // 从 VPS 重开
					} else {
						h.appendHist(pkt)
					}
				}
				if f != nil {
					f.Write(pkt)
				}
				atomic.AddInt64(&frames, 1)
				atomic.StoreInt64(&lastFrame, time.Now().UnixNano())
			}
		},
		OnClosed: func(err error) {
			// 只记日志。lan 包内部有重连逻辑，这里退出会导致重启风暴。
			// 真正卡死由看门狗兜底（30 秒无帧才退）。
			log.Printf("流关闭: %v", err)
		},
		OnControl: func(n int) {
			log.Printf("控制消息 %d 字节", n)
		},
	})

	go func() {
		for range time.Tick(5 * time.Second) {
			log.Printf("帧 %d  客户端 %d", atomic.LoadInt64(&frames), h.count())
		}
	}()

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		cancel()
	}()

	// 重连退避：失败就等更久，避免连续抢摄像头会话槽位触发限流
	backoff := 5 * time.Second
	for attempt := 1; ; attempt++ {
		log.Printf("连接 %s ...（第 %d 次）", *ip, attempt)
		start := time.Now()
		err := cli.Start(ctx)
		if err == nil {
			<-ctx.Done()
			return
		}
		// 跑够 60 秒说明会话是健康的，重置退避
		if time.Since(start) > 60*time.Second {
			backoff = 5 * time.Second
		}
		log.Printf("启动失败: %v，等待 %v", err, backoff)
		time.Sleep(backoff)
		if backoff < 5*time.Minute {
			backoff *= 2
		}
	}
}

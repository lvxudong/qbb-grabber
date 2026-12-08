package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lvxudong/qbb-grabber/lan"
)

func main() {
	ip := flag.String("ip", "", "摄像头 IP，--mac 找不到时的兜底")
	mac := flag.String("mac", "", "摄像头 MAC，用于自动发现 IP")
	devID := flag.String("dev-id", "", "设备 ID")
	localKey := flag.String("local-key", "", "localKey")
	password := flag.String("password", "", "P2P 密码")
	uid := flag.String("uid", "", "账号 uid（可选，设备不校验）")
	listen := flag.String("listen", "127.0.0.1", "TCP 监听地址")
	port := flag.Int("port", 5080, "TCP 端口")
	outFile := flag.String("out", "", "同时写文件")
	clarity := flag.Uint("clarity", 8, "清晰度 2=720p 4=1080p 8=3840x2160")
	distinctIV := flag.Bool("distinct-candidate-iv", false, "candidate 帧使用独立 GCM IV（需实测设备是否接受）")
	flag.Parse()

	// 凭据也支持环境变量，避免出现在 ps 输出和 shell 历史里
	envStr(devID, "QBB_DEV_ID")
	envStr(localKey, "QBB_LOCAL_KEY")
	envStr(password, "QBB_PASSWORD")

	if *devID == "" || *localKey == "" || *password == "" {
		log.Fatalf("必须提供 --dev-id / --local-key / --password（或用 QBB_DEV_ID / QBB_LOCAL_KEY / QBB_PASSWORD）")
	}
	switch *clarity {
	case 2, 4, 8:
	default:
		log.Fatalf("--clarity 只支持 2（720p）、4（1080p）、8（4K），收到 %d", *clarity)
	}
	if *ip == "" && *mac == "" {
		log.Fatalf("必须提供 --mac 或 --ip")
	}

	ln, err := net.Listen("tcp", net.JoinHostPort(*listen, itoa(*port)))
	if err != nil {
		log.Fatalf("监听失败: %v", err)
	}
	log.Printf("TCP 输出: %s", ln.Addr())

	h := newHub()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if tc, ok := c.(*net.TCPConn); ok {
				tc.SetNoDelay(true)
			}
			h.add(c)
		}
	}()

	var f *os.File
	if *outFile != "" {
		f, err = os.Create(*outFile)
		if err != nil {
			log.Fatalf("打开输出文件失败: %v", err)
		}
		defer f.Close()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		log.Printf("收到退出信号")
		cancel()
	}()

	var frames int64
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
				inc, ap, paci := fuStats()
				msg := fmt.Sprintf("帧 %d  客户端 %d", atomic.LoadInt64(&frames), h.count())
				if inc+ap+paci > 0 {
					msg += fmt.Sprintf("  FU丢弃 %d(Aggregation %d, PACI %d)", inc, ap, paci)
				}
				log.Print(msg)
			}
		}
	}()

	runLoop(ctx, *ip, *mac, *devID, *localKey, *password, *uid, uint32(*clarity), *distinctIV, h, f, &frames)
}

// runLoop 负责重连。
//
// lan.Client 的 Start 是一次性的：Start 失败会内部 Close，同一个实例再 Start
// 只会返回 net.ErrClosed。所以每轮重试必须新建 Client。
func runLoop(ctx context.Context, ip, mac, devID, localKey, password, uid string, clarity uint32,
	distinctIV bool, h *hub, f *os.File, frames *int64) {

	backoff := 5 * time.Second
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return
		}

		// 每轮重连前重新发现 IP，DHCP 换地址后不用重启进程
		target := ip
		if mac != "" {
			if found := discoverCamera(mac); found != "" {
				if found != target {
					log.Printf("自动发现摄像头: %s（原配置 %s）", found, target)
				}
				target = found
			} else if target == "" {
				log.Printf("发现失败且没有 --ip 兜底，跳过这一轮")
				if !sleepCtx(ctx, backoff) {
					return
				}
				backoff = nextBackoff(backoff)
				continue
			}
		}

		closed := make(chan struct{})
		var once sync.Once

		cli := lan.NewClient(lan.ClientConfig{
			DeviceID:            devID,
			LocalKey:            localKey,
			Password:            password,
			UID:                 uid,
			IP:                  target,
			Clarity:             clarity,
			DistinctCandidateIV: distinctIV,
			OnVideo: func(v *lan.VideoFrame) {
				emit(h, f, frames, v.NAL)
			},
			OnClosed: func(err error) {
				log.Printf("流中断: %v", err)
				once.Do(func() { close(closed) })
			},
		})

		log.Printf("连接 %s ...（第 %d 次）", target, attempt)
		start := time.Now()
		err := cli.Start(ctx)

		if err == nil {
			// Start 成功表示握手完成，会话在后台跑；等中断或退出
			select {
			case <-ctx.Done():
				cli.Close()
				return
			case <-closed:
				// 流断了，主动关闭释放摄像头会话槽位
				cli.Close()
			}
		} else {
			cli.Close()
			if ctx.Err() != nil {
				return
			}
			log.Printf("启动失败: %v", err)
		}

		// 跑够 60 秒说明会话是健康的，重置退避
		if time.Since(start) > 60*time.Second {
			backoff = 5 * time.Second
		}
		log.Printf("等待 %v 后重连", backoff)
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

// envStr 在 flag 没给值时用环境变量补上。
func envStr(v *string, key string) {
	if *v == "" {
		if e := os.Getenv(key); e != "" {
			*v = e
		}
	}
}

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 5*time.Minute {
		return 5 * time.Minute
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func emit(h *hub, f *os.File, frames *int64, rtp []byte) {
	for _, nal := range fuFeed(rtp) {
		pkt := make([]byte, 0, 4+len(nal))
		pkt = append(pkt, 0, 0, 0, 1)
		pkt = append(pkt, nal...)

		h.send(pkt)
		if f != nil {
			f.Write(pkt)
		}
		atomic.AddInt64(frames, 1)

		t := (nal[0] >> 1) & 0x3F
		dumpf("NAL type=%d len=%d", t, len(pkt))
		if t == 32 {
			h.resetHist(pkt)
		} else {
			h.appendHist(pkt)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return strings.TrimLeft(string(b[i:]), "\x00")
}

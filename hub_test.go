package main

import (
	"net"
	"testing"
	"time"
)

// 用 net.Pipe 当客户端，验证接入时先收到历史，再收到实时帧，中间不漏。
func TestHubHistoryThenLive(t *testing.T) {
	h := newHub()
	h.resetHist([]byte("HIST"))

	server, client := net.Pipe()
	defer client.Close()

	cl := h.add(server)
	defer h.remove(cl)

	// 等待写协程把历史发出去
	buf := make([]byte, 16)
	client.SetReadDeadline(time.Now().Add(time.Second))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatalf("读取历史失败: %v", err)
	}
	if string(buf[:n]) != "HIST" {
		t.Fatalf("期望 HIST，得到 %q", buf[:n])
	}

	h.send([]byte("LIVE"))
	client.SetReadDeadline(time.Now().Add(time.Second))
	n, err = client.Read(buf)
	if err != nil {
		t.Fatalf("读取实时帧失败: %v", err)
	}
	if string(buf[:n]) != "LIVE" {
		t.Fatalf("期望 LIVE，得到 %q", buf[:n])
	}
}

// 客户端不读数据时，广播不能阻塞。
func TestHubSendNonBlocking(t *testing.T) {
	h := newHub()
	server, client := net.Pipe()
	defer client.Close()

	cl := h.add(server)
	defer h.remove(cl)
	// 不读 client，队列会被填满
	done := make(chan struct{})
	go func() {
		for i := 0; i < clientQueueDepth+100; i++ {
			h.send([]byte("x"))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("send 阻塞了")
	}
}

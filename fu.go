package main

// HEVC FU-A 重组。
//
// RTP 载荷的格式（RFC 7798）：
//   单个 NAL  : PayloadHdr(2) + 数据
//   FU-A 分片 : PayloadHdr(2) + FU header(1) + 数据
//                FU header 的 S/E 位标记首片/末片，低 6 位是原始 NAL 类型
//   AP  聚合   : PayloadHdr(2) + 若干 (16 位长度 + NAL)
//
// PayloadHdr 第 0 字节是 0x62（F=0, Type=49, LayerId=0, TID=1），
// 所以 FU 判断条件是 payload[0]==0x62。

import (
	"log"
	"sync"
)

type fuAssembler struct {
	mu    sync.Mutex
	buf   []byte
	busy  bool
	stamp uint64
	// 统计，便于排查
	droppedIncomplete int
	droppedAP         int
	droppedPACI       int
}

var fa fuAssembler

func fuFeed(rtp []byte) [][]byte {
	fa.mu.Lock()
	defer fa.mu.Unlock()
	return fa.feed(rtp, 0)
}

func (f *fuAssembler) feed(rtp []byte, ts uint64) [][]byte {
	if len(rtp) < 2 {
		return nil
	}

	nalType := (rtp[0] >> 1) & 0x3F

	// SEI(39) 和 AUD(35) 解码器不需要，留在码流里会让部分解码器
	// 报 "PPS id out of range"。
	if nalType == 39 || nalType == 35 {
		return nil
	}

	// 非 FU 的载荷：AP(48) 和 PACI(50) 解码器不认识，直接丢弃并记录
	switch nalType {
	case 48:
		f.droppedAP++
		if f.droppedAP == 1 {
			log.Printf("丢弃 AP 聚合包（暂不支持），后续同类不再打印")
		}
		return nil
	case 50:
		f.droppedPACI++
		if f.droppedPACI == 1 {
			log.Printf("丢弃 PACI 包（暂不支持），后续同类不再打印")
		}
		return nil
	}

	// 单个完整 NAL
	if nalType != 49 {
		return [][]byte{rtp}
	}

	if len(rtp) < 3 {
		return nil
	}

	fu := rtp[2]
	start := fu&0x80 != 0
	end := fu&0x40 != 0
	inner := fu & 0x3F

	// 新帧开始但上一帧没收完：说明中间丢片了，整个 NAL 作废
	if start && f.busy {
		f.droppedIncomplete++
		if f.droppedIncomplete == 1 {
			log.Printf("FU 分片不完整，丢弃当前 NAL（后续同类不再打印）")
		}
		f.buf = nil
		f.busy = false
	}

	// 时间戳变化而缓冲还没结束，同样说明丢片
	if f.busy && ts != 0 && ts != f.stamp {
		f.droppedIncomplete++
		f.buf = nil
		f.busy = false
	}

	if start {
		hdr := []byte{(rtp[0] & 0x81) | (inner << 1), rtp[1]}
		f.buf = append([]byte{}, hdr...)
		f.buf = append(f.buf, rtp[3:]...)
		f.busy = true
		f.stamp = ts
	} else if f.busy {
		f.buf = append(f.buf, rtp[3:]...)
	}

	if end && f.busy {
		out := f.buf
		f.buf = nil
		f.busy = false
		return [][]byte{out}
	}

	// 没收完或者丢了起始片，暂时没有输出
	if !f.busy && !end {
		return nil
	}
	return nil
}

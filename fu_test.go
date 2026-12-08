package main

import (
	"bytes"
	"testing"
)

// 构造一个 FU 分片：payloadHdr(2) + fuHeader(1) + 数据
func fuFrag(start, end bool, inner byte, data []byte) []byte {
	var fh byte = inner
	if start {
		fh |= 0x80
	}
	if end {
		fh |= 0x40
	}
	return append([]byte{0x62, 0x01, fh}, data...)
}

func TestFUReassemble(t *testing.T) {
	fa := &fuAssembler{}
	if got := fa.feed(fuFrag(true, false, 19, []byte{0xAA, 0xBB}), 1); got != nil {
		t.Fatalf("首片不应输出，得到 %d 个", len(got))
	}
	if got := fa.feed(fuFrag(false, true, 19, []byte{0xCC}), 1); len(got) != 1 {
		t.Fatalf("末片应输出 1 个，得到 %d", len(got))
	} else if !bytes.Equal(got[0], []byte{0x26, 0x01, 0xAA, 0xBB, 0xCC}) {
		t.Fatalf("重组结果错误: %x", got[0])
	}
}

func TestFUIncompleteDiscarded(t *testing.T) {
	fa := &fuAssembler{}
	fa.feed(fuFrag(true, false, 19, []byte{0x01}), 1)
	// 上一帧没收完，直接来新的首片，应该丢弃旧缓冲
	fa.feed(fuFrag(true, true, 19, []byte{0x02}), 2)
	if fa.droppedIncomplete != 1 {
		t.Fatalf("应记录 1 次不完整丢弃，得到 %d", fa.droppedIncomplete)
	}
}

func TestFUTimestampGap(t *testing.T) {
	fa := &fuAssembler{}
	fa.feed(fuFrag(true, false, 19, []byte{0x01}), 100)
	// 时间戳变了但还没结束，说明丢片
	fa.feed(fuFrag(false, false, 19, []byte{0x02}), 200)
	if fa.busy {
		t.Fatal("时间戳变化后缓冲应作废")
	}
}

func TestFUDropAggregation(t *testing.T) {
	fa := &fuAssembler{}
	if got := fa.feed([]byte{0x60, 0x01, 0x00, 0x02}, 1); got != nil {
		t.Fatal("AP 包应被丢弃")
	}
	if fa.droppedAP != 1 {
		t.Fatalf("应记录 1 次 AP 丢弃，得到 %d", fa.droppedAP)
	}
}

func TestSingleNALPassthrough(t *testing.T) {
	fa := &fuAssembler{}
	nal := []byte{0x40, 0x01, 0x0C, 0x01}
	got := fa.feed(nal, 1)
	if len(got) != 1 || !bytes.Equal(got[0], nal) {
		t.Fatalf("单个 NAL 应原样输出")
	}
}

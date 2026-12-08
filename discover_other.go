//go:build !darwin && !linux

package main

// 其他平台没有实现 ARP 表读取，只能用 --ip 指定地址。

import "log"

func findIPByMAC(mac string) string { return "" }

func discoverCamera(mac string) string {
	log.Printf("当前平台不支持按 MAC 自动发现，请用 --ip 指定地址")
	return ""
}

package main

import "testing"

func TestFindIPByInvalidMAC(t *testing.T) {
	for _, bad := range []string{"", "xx:xx:xx:xx:xx:xx", "a0:ff:22"} {
		if ip := findIPByMAC(bad); ip != "" {
			t.Fatalf("%q 应返回空，得到 %q", bad, ip)
		}
	}
}

// 不存在的 MAC 应返回空而不是 panic。
func TestFindIPByUnknownMAC(t *testing.T) {
	if ip := findIPByMAC("02:00:00:00:00:01"); ip != "" {
		t.Fatalf("应返回空，得到 %q", ip)
	}
}

package main

import (
	"os"
	"testing"
)

func TestEnvStr(t *testing.T) {
	v := ""
	os.Setenv("QBB_TEST_KEY", "from-env")
	defer os.Unsetenv("QBB_TEST_KEY")

	envStr(&v, "QBB_TEST_KEY")
	if v != "from-env" {
		t.Fatalf("期望 from-env，得到 %q", v)
	}
}

// flag 给了值时不被环境变量覆盖。
func TestEnvStrKeepsFlag(t *testing.T) {
	v := "from-flag"
	os.Setenv("QBB_TEST_KEY2", "from-env")
	defer os.Unsetenv("QBB_TEST_KEY2")

	envStr(&v, "QBB_TEST_KEY2")
	if v != "from-flag" {
		t.Fatalf("期望 from-flag，得到 %q", v)
	}
}

func TestNextBackoff(t *testing.T) {
	if got := nextBackoff(5e9); got != 10e9 {
		t.Fatalf("5s 应变成 10s，得到 %v", got)
	}
	if got := nextBackoff(4 * 60e9); got != 5*60e9 {
		t.Fatalf("超过上限应收敛到 5m，得到 %v", got)
	}
}

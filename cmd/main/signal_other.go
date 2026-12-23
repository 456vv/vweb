//go:build !unix

package main

import "os"

// termSignals 返回触发优雅关闭的信号集合（windows / plan9 / js 等非 unix 目标）。
//
// Windows 上 CTRL_C_EVENT、CTRL_BREAK_EVENT、CTRL_CLOSE_EVENT、
// CTRL_LOGOFF_EVENT、CTRL_SHUTDOWN_EVENT 都由 runtime 统一映射为 os.Interrupt，
// 因此这里只需注册 os.Interrupt；Plan 9 与 js 只有中断语义，同理。
func termSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

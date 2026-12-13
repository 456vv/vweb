//go:build unix

package main

import (
	"os"
	"syscall"
)

// termSignals 返回触发优雅关闭的信号集合（unix）。
//
// 刻意只保留 SIGINT 与 SIGTERM：
//   - SIGQUIT 留给 Go 运行时打印 goroutine dump，这是线上排障的惯例，
//     混进退出信号集后 kill -QUIT 只会关站而不出栈（VW-22）；
//   - SIGHUP / SIGUSR1 / SIGUSR2 保持默认处置，将来可用于 reload 等语义。
func termSignals() []os.Signal {
	return []os.Signal{syscall.SIGINT, syscall.SIGTERM}
}

//go:build dynamic_wazy || general

package dynamic

import (
	"os"

	"github.com/456vv/vweb/v3"
	"github.com/456vv/x/vweb_dynamic"
	"github.com/samyfodil/wazy/imports/wasip2"
)

func init() {
	dynamicList["wasm"] = func() vweb.DynamicTemplater {
		wazy := &vweb_dynamic.Wazy{
			ComponentStdout:           os.Stdout,
			ComponentStderr:           os.Stderr,
			ComponentStdin:            nil,
			ComponentEnv:              nil,
			ComponentArgs:             nil,
			ComponentFS:               nil,
			ComponentInitialCWD:       "",
			ComponentMaxResponseBytes: 1024 << 10, // 最大1MB
			ComponentWASITweak:        func(cfg *wasip2.WASIConfig) {},
			ComponentNetwork:          vweb_dynamic.ComponentNetworkAuto,
			ReadOnlyCache:             false,
			RootAsFirstArg:            true,
			ReuseInstances:            true,
			MaxIdleInstances:          0,
		}

		return wazy
	}
}

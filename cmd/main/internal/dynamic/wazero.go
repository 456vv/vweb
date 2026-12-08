//go:build dynamic_wazero || general

package dynamic

import (
	"github.com/456vv/vweb/v3"
	"github.com/456vv/x/vweb_dynamic"
)

func init() {
	dynamicList["wasm"] = func() vweb.DynamicTemplater {
		wazero := &vweb_dynamic.Wazero{
			CloseOnContextDone: false,
			ReuseInstances:     true,
			MaxIdleInstances:   0,
			RootAsFirstArg:     true,
		}
		return wazero
	}
}

//go:build dynamic_igop || general

package dynamic

import (
	"github.com/456vv/vweb/v3"
	"github.com/456vv/x/vweb_dynamic"
)

func init() {
	dynamicList["igop"] = func() vweb.DynamicTemplater {
		return new(vweb_dynamic.Ixgo)
	}
}

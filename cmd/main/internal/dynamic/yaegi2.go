//go:build dynamic_yaegi2 || general

package dynamic

import (
	"github.com/456vv/vweb/v3"
	"github.com/456vv/x/vweb_dynamic"
)

func init() {
	dynamicList["yaegi2"] = func() vweb.DynamicTemplater {
		return new(vweb_dynamic.Yaegi2)
	}
}

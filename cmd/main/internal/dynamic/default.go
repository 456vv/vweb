package dynamic

import (
	"fmt"

	"github.com/456vv/vweb/v3"
)

var dynamicList = make(map[string]func() vweb.DynamicTemplater)

func Module(name string) (vweb.DynamicTemplater, error) {
	if d, ok := dynamicList[name]; ok {
		return d(), nil
	}
	return nil, fmt.Errorf("vweb: the file type %q does not support dynamic parsing", name)
}

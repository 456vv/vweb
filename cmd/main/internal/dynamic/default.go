package dynamic

import (
	"errors"

	"github.com/456vv/vweb/v3"
)

var dynamicList = make(map[string]func() vweb.DynamicTemplater)

func Module(name string) (vweb.DynamicTemplater, error) {
	switch name {
	case "wasm", "wasm-01000000", "wasm-02000000":
		name = "wasm"
	}
	if d, ok := dynamicList[name]; ok {
		return d(), nil
	}
	return nil, errors.New("vweb: the file type does not support dynamic parsing")
}

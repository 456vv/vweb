module github.com/456vv/vweb/v3

go 1.27.0

replace github.com/traefik/yaegi/v2 => github.com/456vv/x/yaegi_v2/v2 v2.0.0-20261221135156-42273a740234

require (
	github.com/456vv/vconnpool/v3 v3.6.5
	github.com/456vv/verror v1.1.0
	github.com/456vv/vmap/v2 v2.4.2
	github.com/456vv/x/vweb_dynamic v0.0.0-20261221124337-29d4dae56a02
	github.com/456vv/x/watch v0.0.0-20261221124337-29d4dae56a02
	github.com/fsnotify/fsnotify v1.10.1
	github.com/goccy/go-yaml v1.19.2
	github.com/issue9/assert/v4 v4.3.1
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/quic-go/quic-go v0.66.0
	github.com/samyfodil/wazy v0.9.1
	github.com/ugorji/go/codec v1.3.2
	golang.org/x/crypto v0.61.0
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
)

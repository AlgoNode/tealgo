module github.com/AlgoNode/tealgo/cmd/tealgo-lsp

go 1.27.0

require (
	github.com/AlgoNode/tealgo v0.0.0
	github.com/owenrumney/go-lsp v0.3.1
)

require (
	filippo.io/edwards25519 v1.1.1 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
)

replace github.com/AlgoNode/tealgo => ../..

module github.com/nerdwave-nick/lexmechanic/lexmechanics/quad-cortex

go 1.27.0

require (
	github.com/nerdwave-nick/go-quadcortex/coros4.2.0 v0.3.0
	github.com/nerdwave-nick/lexmechanic v0.0.0
	github.com/nerdwave-nick/nwcli v0.4.0
)

require (
	github.com/nerdwave-nick/nw-hidraw v0.1.0 // indirect
	google.golang.org/protobuf v1.36.11 // indirect
)

replace github.com/nerdwave-nick/lexmechanic => ../..

// makepkg works beneath packaging/arch; pkg/ there cannot be read.
ignore ./packaging

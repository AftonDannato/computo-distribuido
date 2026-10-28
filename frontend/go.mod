module github.com/AftonDannato/computo-distribuido/frontend

go 1.26.6

require (
	github.com/AftonDannato/computo-distribuido/proto_gen v0.0.0
	google.golang.org/grpc v1.85.0
)

require (
	golang.org/x/net v0.60.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260817212433-ac3dfec99bb1 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/AftonDannato/computo-distribuido/proto_gen => ../proto_gen

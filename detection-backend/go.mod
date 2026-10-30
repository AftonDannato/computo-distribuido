module github.com/AftonDannato/computo-distribuido/detection-backend

go 1.26.6

require github.com/lib/pq v1.12.3

require (
	github.com/AftonDannato/computo-distribuido/kafka/kafka_events v0.0.0
	github.com/AftonDannato/computo-distribuido/kafka/kafkax v0.0.0-00010101000000-000000000000
	github.com/AftonDannato/computo-distribuido/proto_gen v0.0.0
	github.com/google/uuid v1.6.0
	github.com/segmentio/kafka-go v0.4.51
	google.golang.org/grpc v1.85.0
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/klauspost/compress v1.15.9 // indirect
	github.com/pierrec/lz4/v4 v4.1.15 // indirect
	golang.org/x/net v0.60.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260817212433-ac3dfec99bb1 // indirect
)

replace github.com/AftonDannato/computo-distribuido/proto_gen => ../proto_gen

replace github.com/AftonDannato/computo-distribuido/kafka/kafka_events => ../kafka/kafka_events

replace github.com/AftonDannato/computo-distribuido/kafka/kafkax => ../kafka/kafkax

package kafkax

import (
	"context"
	"errors"
	"log"
	"net"
	"strconv"
	"time"

	"github.com/AftonDannato/computo-distribuido/proto_gen/telemetry"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel/trace"
)

func EnsureTopic(broker, topic string, partitions int) error {
	conn, err := kafka.Dial("tcp", broker)
	if err != nil {
		return err
	}
	defer conn.Close()

	controller, err := conn.Controller()
	if err != nil {
		return err
	}

	ctrl, err := kafka.Dial("tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
	if err != nil {
		return err
	}
	defer ctrl.Close()

	return ctrl.CreateTopics(kafka.TopicConfig{
		Topic:             topic,
		NumPartitions:     partitions,
		ReplicationFactor: 1,
	})
}

func NewWriter(brokers []string, topic string) *kafka.Writer {
	return &kafka.Writer{
		Addr:         kafka.TCP(brokers...),
		Topic:        topic,
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
	}
}

type Handler func(ctx context.Context, msg kafka.Message) error

func Consume(ctx context.Context, brokers []string, topic string, groupID string, handle Handler) error {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     brokers,
		Topic:       topic,
		GroupID:     groupID,
		StartOffset: kafka.FirstOffset,
		MinBytes:    1,
		MaxBytes:    10e6,
	})
	defer reader.Close()

	for {
		msg, err := reader.FetchMessage(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}

		parent := telemetry.Extract(ctx, func(key string) string {
			for _, header := range msg.Headers {
				if header.Key == key {
					return string(header.Value)
				}
			}
			return ""
		})
		err = telemetry.Track(parent, trace.SpanKindConsumer, "kafka_consumer", topic, func(ctx context.Context) error {
			return processWithRetry(ctx, handle, msg, 3)
		})
		if err != nil {
			log.Printf("Error procesando mensaje partition=%d offset=%d: %v", msg.Partition, msg.Offset, err)
			return err
		}

		if err := reader.CommitMessages(ctx, msg); err != nil {
			return err
		}
	}
}

func processWithRetry(ctx context.Context, handler Handler, msg kafka.Message, attempts int) error {
	var err error

	for i := 1; i <= attempts; i++ {
		if err = handler(ctx, msg); err == nil {
			return nil
		}
		log.Printf("Intento %d/%d falló: %v", i, attempts, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(i) * 500 * time.Millisecond):
		}
	}

	return err
}

func Publish(ctx context.Context, writer *kafka.Writer, msg kafka.Message) error {
	return telemetry.Track(ctx, trace.SpanKindProducer, "kafka_producer", writer.Topic, func(ctx context.Context) error {
		telemetry.Inject(ctx, func(key, value string) {
			msg.Headers = append(msg.Headers, kafka.Header{Key: key, Value: []byte(value)})
		})
		return writer.WriteMessages(ctx, msg)
	})
}

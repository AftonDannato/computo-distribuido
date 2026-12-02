package controllers

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/AftonDannato/computo-distribuido/events-backend/models"
	kafkaevents "github.com/AftonDannato/computo-distribuido/kafka/kafka_events"
	"github.com/AftonDannato/computo-distribuido/kafka/kafkax"
	proto_gen "github.com/AftonDannato/computo-distribuido/proto_gen"
	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Controlador de eventos que almacena el modelo de eventos
type EventController struct {
	model *models.EventModel
	proto_gen.UnimplementedEventsServiceServer
	producer *kafka.Writer
}

// Función para crear el controlador de eventos
func NewEventController(model *models.EventModel, producer *kafka.Writer) *EventController {
	return &EventController{
		model:    model,
		producer: producer,
	}
}

func eventToProto(event models.Event) *proto_gen.Event {
	return &proto_gen.Event{
		Id:        int32(event.ID),
		Origen:    event.Origen,
		Tipo:      event.Tipo,
		Severidad: event.Severidad,
		Fecha:     timestamppb.New(event.Fecha),
		Atendido:  event.Atendido,
	}
}

func (controller *EventController) fetchEvents(fetch func() ([]models.Event, error)) ([]*proto_gen.Event, error) {
	events, err := fetch()
	if err != nil {
		return nil, status.Error(codes.Internal, "Error al obtener los eventos")
	}

	protoEvents := make([]*proto_gen.Event, 0, len(events))

	for _, event := range events {
		protoEvents = append(protoEvents, eventToProto(event))
	}

	return protoEvents, nil
}

func (controller *EventController) GetAllEvents(ctx context.Context, _ *proto_gen.GetAllEventsRequest) (
	*proto_gen.GetAllEventsResponse, error) {
	events, err := controller.fetchEvents(controller.model.GetAllEvents)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetAllEventsResponse{Events: events}, nil
}

func (controller *EventController) GetCriticalEvents(ctx context.Context, _ *proto_gen.GetCriticalEventsRequest) (
	*proto_gen.GetCriticalEventsResponse, error) {
	events, err := controller.fetchEvents(controller.model.GetCriticalEvents)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetCriticalEventsResponse{Events: events}, nil
}

func (controller *EventController) CreateEvent(ctx context.Context, request *proto_gen.CreateEventRequest) (
	*proto_gen.CreateEventResponse, error) {
	if request.Severidad != "Media" && request.Severidad != "Alta" && request.Severidad != "Crítica" {
		return nil, status.Error(codes.InvalidArgument, "Severidad inválida")
	}

	evento := models.Event{
		Origen:    request.Origen,
		Tipo:      request.Tipo,
		Severidad: request.Severidad,
	}

	eventoCreado, err := controller.model.CreateEvent(evento)

	if err != nil {
		return nil, status.Error(codes.Internal, "Error al crear el evento")
	}

	eventoKafka := kafkaevents.EventCreated{
		MessageID: uuid.NewString(),
		ID:        eventoCreado.ID,
		Origen:    eventoCreado.Origen,
		Tipo:      eventoCreado.Tipo,
		Severidad: eventoCreado.Severidad,
		Fecha:     eventoCreado.Fecha,
	}

	payload, err := json.Marshal(eventoKafka)
	if err != nil {
		return nil, status.Error(codes.Internal, "Error al codificar el evento")
	}

	err = kafkax.Publish(ctx, controller.producer, kafka.Message{
		Key:   []byte(strconv.Itoa(eventoCreado.ID)),
		Value: payload,
		Headers: []kafka.Header{
			{
				Key:   "event-type",
				Value: []byte("EventCreated"),
			},
		},
	})

	if err != nil {
		return nil, status.Error(codes.Unavailable, "Error al publicar el evento")
	}

	return &proto_gen.CreateEventResponse{}, nil
}

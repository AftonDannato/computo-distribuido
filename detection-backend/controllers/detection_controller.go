package controllers

import (
	"context"
	"encoding/json"
	"log"
	"strconv"

	"github.com/AftonDannato/computo-distribuido/detection-backend/models"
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
type DetectionController struct {
	model *models.DetectionModel
	proto_gen.UnimplementedDetectionServiceServer
	producer  *kafka.Writer
	processed map[string]struct{}
}

// Función para crear el controlador de eventos
func NewDetectionController(model *models.DetectionModel, producer *kafka.Writer) *DetectionController {
	return &DetectionController{
		model:     model,
		producer:  producer,
		processed: make(map[string]struct{}),
	}
}

func alertToProto(alert models.Alert) *proto_gen.Alert {
	return &proto_gen.Alert{
		Id:        int32(alert.ID),
		EventoId:  int32(alert.EventoID),
		Regla:     alert.Regla,
		Severidad: alert.Severidad,
		Fecha:     timestamppb.New(alert.Fecha),
	}
}

func (controller *DetectionController) fetchAlerts(fetch func() ([]models.Alert, error)) ([]*proto_gen.Alert, error) {
	alerts, err := fetch()
	if err != nil {
		return nil, status.Error(codes.Internal, "Error al obtener las alertas")
	}

	protoAlerts := make([]*proto_gen.Alert, 0, len(alerts))

	for _, alert := range alerts {
		protoAlerts = append(protoAlerts, alertToProto(alert))
	}

	return protoAlerts, nil
}

func (controller *DetectionController) GetAllAlerts(ctx context.Context, _ *proto_gen.GetAllAlertsRequest) (
	*proto_gen.GetAllAlertsResponse, error) {
	alerts, err := controller.fetchAlerts(controller.model.GetAllAlerts)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetAllAlertsResponse{Alerts: alerts}, nil
}

func (controller *DetectionController) GetCriticalAlerts(ctx context.Context, _ *proto_gen.GetCriticalAlertsRequest) (
	*proto_gen.GetCriticalAlertsResponse, error) {
	alerts, err := controller.fetchAlerts(controller.model.GetCriticalAlerts)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetCriticalAlertsResponse{Alerts: alerts}, nil
}

func (controller *DetectionController) createAndPublishAlert(
	ctx context.Context,
	alerta models.Alert,
) (models.Alert, error) {
	alertaCreada, err := controller.model.CreateAlert(alerta)
	if err != nil {
		return models.Alert{}, err
	}

	alertaKafka := kafkaevents.AlertCreated{
		MessageID: uuid.NewString(),
		ID:        alertaCreada.ID,
		EventoID:  alertaCreada.EventoID,
		Regla:     alertaCreada.Regla,
		Severidad: alertaCreada.Severidad,
		Fecha:     alertaCreada.Fecha,
	}

	payload, err := json.Marshal(alertaKafka)
	if err != nil {
		return models.Alert{}, err
	}

	err = kafkax.Publish(ctx, controller.producer, kafka.Message{
		Key:   []byte(strconv.Itoa(alertaCreada.ID)),
		Value: payload,
		Headers: []kafka.Header{
			{
				Key:   "event-type",
				Value: []byte("AlertCreated"),
			},
		},
	})
	if err != nil {
		return models.Alert{}, err
	}

	return alertaCreada, nil
}

func (controller *DetectionController) HandleEventCreated(ctx context.Context, msg kafka.Message) error {
	var event kafkaevents.EventCreated

	if err := json.Unmarshal(msg.Value, &event); err != nil {
		return err
	}

	if _, seen := controller.processed[event.MessageID]; seen {
		log.Printf("[detection] Mensaje duplicado %s ignorado", event.MessageID)
		return nil
	}

	log.Printf(
		"[detection] Evento recibido: id=%d origen=%s tipo=%s severidad=%s (partition=%d offset=%d)",
		event.ID,
		event.Origen,
		event.Tipo,
		event.Severidad,
		msg.Partition,
		msg.Offset,
	)

	if event.Severidad == "Crítica" {
		alerta := models.Alert{
			EventoID:  event.ID,
			Regla:     "Evento de severidad crítica",
			Severidad: "Crítica",
		}

		alertaCreada, err := controller.createAndPublishAlert(ctx, alerta)
		if err != nil {
			return err
		}

		log.Printf(
			"[detection] Alerta %d creada y publicada",
			alertaCreada.ID,
		)
	}

	controller.processed[event.MessageID] = struct{}{}

	return nil
}

func (controller *DetectionController) CreateAlert(ctx context.Context, request *proto_gen.CreateAlertRequest) (
	*proto_gen.CreateAlertResponse, error) {
	var severidad string

	switch request.Regla {
	case "Evento de severidad crítica":
		severidad = "Crítica"
	case "Prueba":
		severidad = "Media"
	default:
		return nil, status.Error(codes.InvalidArgument, "Regla inválida")
	}

	alerta := models.Alert{
		EventoID:  int(request.EventoId),
		Regla:     request.Regla,
		Severidad: severidad,
	}

	_, err := controller.createAndPublishAlert(ctx, alerta)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "Error al publicar la alerta")
	}

	return &proto_gen.CreateAlertResponse{}, nil
}

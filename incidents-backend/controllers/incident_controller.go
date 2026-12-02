package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"strconv"

	"github.com/AftonDannato/computo-distribuido/incidents-backend/models"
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
type IncidentController struct {
	model *models.IncidentModel
	proto_gen.UnimplementedIncidentsServiceServer
	producer  *kafka.Writer
	processed map[string]struct{}
}

// Función para crear el controlador de eventos
func NewIncidentController(model *models.IncidentModel, producer *kafka.Writer) *IncidentController {
	return &IncidentController{
		model:     model,
		producer:  producer,
		processed: make(map[string]struct{}),
	}
}

func incidentToProto(incident models.Incident) *proto_gen.Incident {
	protoIncident := &proto_gen.Incident{
		Id:            int32(incident.ID),
		AlertaId:      int32(incident.AlertaID),
		Descripcion:   incident.Descripcion,
		Estado:        incident.Estado,
		FechaCreacion: timestamppb.New(incident.FechaCreacion),
	}

	if incident.FechaCierre != nil {
		protoIncident.FechaCierre = timestamppb.New(*incident.FechaCierre)
	}

	return protoIncident
}

func (controller *IncidentController) fetchIncidents(fetch func() ([]models.Incident, error)) ([]*proto_gen.Incident, error) {
	incidents, err := fetch()
	if err != nil {
		return nil, status.Error(codes.Internal, "Error al obtener los incidentes")
	}

	protoIncidents := make([]*proto_gen.Incident, 0, len(incidents))

	for _, incident := range incidents {
		protoIncidents = append(protoIncidents, incidentToProto(incident))
	}

	return protoIncidents, nil
}

func (controller *IncidentController) GetAllIncidents(ctx context.Context, _ *proto_gen.GetAllIncidentsRequest) (
	*proto_gen.GetAllIncidentsResponse, error) {
	incidents, err := controller.fetchIncidents(controller.model.GetAllIncidents)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetAllIncidentsResponse{
		Incidents: incidents,
	}, nil
}

func (controller *IncidentController) GetOpenIncidents(ctx context.Context, _ *proto_gen.GetOpenIncidentsRequest) (
	*proto_gen.GetOpenIncidentsResponse, error) {
	incidents, err := controller.fetchIncidents(controller.model.GetOpenIncidents)
	if err != nil {
		return nil, err
	}

	return &proto_gen.GetOpenIncidentsResponse{
		Incidents: incidents,
	}, nil
}

func (controller *IncidentController) createAndPublishIncident(
	ctx context.Context,
	incident models.Incident,
) (models.Incident, error) {
	incidentCreado, err := controller.model.CreateIncident(incident)
	if err != nil {
		return models.Incident{}, err
	}

	incidentKafka := kafkaevents.IncidentCreated{
		MessageID:     uuid.NewString(),
		ID:            incidentCreado.ID,
		AlertaID:      incidentCreado.AlertaID,
		Descripcion:   incidentCreado.Descripcion,
		Estado:        incidentCreado.Estado,
		FechaCreacion: incidentCreado.FechaCreacion,
	}

	payload, err := json.Marshal(incidentKafka)
	if err != nil {
		return models.Incident{}, err
	}

	err = kafkax.Publish(ctx, controller.producer, kafka.Message{
		Key:   []byte(strconv.Itoa(incidentCreado.ID)),
		Value: payload,
		Headers: []kafka.Header{
			{
				Key:   "event-type",
				Value: []byte("IncidentCreated"),
			},
		},
	})
	if err != nil {
		return models.Incident{}, err
	}

	return incidentCreado, nil
}

func (controller *IncidentController) HandleAlertCreated(
	ctx context.Context,
	msg kafka.Message,
) error {
	var alert kafkaevents.AlertCreated

	if err := json.Unmarshal(msg.Value, &alert); err != nil {
		return err
	}

	if _, seen := controller.processed[alert.MessageID]; seen {
		log.Printf("[incidents] Mensaje duplicado %s ignorado", alert.MessageID)
		return nil
	}

	log.Printf(
		"[incidents] Alerta recibida: id=%d evento_id=%d regla=%s severidad=%s (partition=%d offset=%d)",
		alert.ID,
		alert.EventoID,
		alert.Regla,
		alert.Severidad,
		msg.Partition,
		msg.Offset,
	)

	if alert.Severidad == "Crítica" {
		incident := models.Incident{
			AlertaID:    alert.ID,
			Descripcion: "Incidente generado a partir de una alerta crítica",
		}

		incidentCreado, err := controller.createAndPublishIncident(ctx, incident)
		if err != nil {
			return err
		}

		log.Printf(
			"[incidents] Incidente %d creado y publicado",
			incidentCreado.ID,
		)
	}

	controller.processed[alert.MessageID] = struct{}{}

	return nil
}

func (controller *IncidentController) CreateIncident(ctx context.Context, request *proto_gen.CreateIncidentRequest) (
	*proto_gen.CreateIncidentResponse, error) {
	incident := models.Incident{
		AlertaID:    int(request.AlertaId),
		Descripcion: request.Descripcion,
	}

	_, err := controller.createAndPublishIncident(ctx, incident)
	if err != nil {
		return nil, status.Error(codes.Internal, "Error al crear o publicar el incidente")
	}

	return &proto_gen.CreateIncidentResponse{}, nil
}

func (controller *IncidentController) CloseIncident(ctx context.Context, request *proto_gen.CloseIncidentRequest) (
	*proto_gen.CloseIncidentResponse, error) {
	err := controller.model.CloseIncident(int(request.Id))

	if err == sql.ErrNoRows {
		return nil, status.Error(
			codes.NotFound,
			"Incidente no encontrado o ya cerrado",
		)
	}

	if err != nil {
		return nil, status.Error(
			codes.Internal,
			"Error al cerrar el incidente",
		)
	}

	return &proto_gen.CloseIncidentResponse{}, nil
}

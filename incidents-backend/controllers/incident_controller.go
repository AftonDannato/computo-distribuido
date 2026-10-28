package controllers

import (
	"context"

	"github.com/AftonDannato/computo-distribuido/incidents-backend/models"
	proto_gen "github.com/AftonDannato/computo-distribuido/proto_gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Controlador de eventos que almacena el modelo de eventos
type IncidentController struct {
	model *models.IncidentModel
	proto_gen.UnimplementedIncidentsServiceServer
}

// Función para crear el controlador de eventos
func NewIncidentController(model *models.IncidentModel) *IncidentController {
	return &IncidentController{
		model: model,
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

func (controller *IncidentController) CreateIncident(ctx context.Context, request *proto_gen.CreateIncidentRequest) (
	*proto_gen.CreateIncidentResponse, error) {
	incident := models.Incident{
		AlertaID:    int(request.AlertaId),
		Descripcion: request.Descripcion,
	}

	if err := controller.model.CreateIncident(incident); err != nil {
		return nil, status.Error(codes.Internal, "Error al crear el incidente")
	}

	return &proto_gen.CreateIncidentResponse{}, nil
}

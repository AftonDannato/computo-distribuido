package controllers

import (
	"context"

	"github.com/AftonDannato/computo-distribuido/detection-backend/models"
	proto_gen "github.com/AftonDannato/computo-distribuido/proto_gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Controlador de eventos que almacena el modelo de eventos
type DetectionController struct {
	model *models.DetectionModel
	proto_gen.UnimplementedDetectionServiceServer
}

// Función para crear el controlador de eventos
func NewDetectionController(model *models.DetectionModel) *DetectionController {
	return &DetectionController{
		model: model,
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

	err := controller.model.CreateAlert(alerta)

	if err != nil {
		return nil, status.Error(codes.Internal, "Error al crear la alerta")
	}

	return &proto_gen.CreateAlertResponse{}, nil
}

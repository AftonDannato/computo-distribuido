FROM golang:1.26-alpine AS build

WORKDIR /app

COPY proto_gen ./proto_gen
COPY detection-backend ./detection-backend
COPY proto_gen ./proto_gen
COPY kafka/kafka_events ./kafka/kafka_events
COPY kafka/kafkax ./kafka/kafkax
COPY detection-backend ./detection-backend

WORKDIR /app/detection-backend

RUN go mod download
RUN go build -o detection-backend .


FROM alpine:latest

WORKDIR /app

COPY --from=build /app/detection-backend/detection-backend .

EXPOSE 8080
EXPOSE 50051
CMD ["./detection-backend"]
FROM golang:1.26-alpine AS build

WORKDIR /app

COPY proto_gen ./proto_gen
COPY incidents-backend ./incidents-backend
COPY kafka/kafka_events ./kafka/kafka_events
COPY kafka/kafkax ./kafka/kafkax

WORKDIR /app/incidents-backend

RUN go mod download
RUN go build -o incidents-backend .


FROM alpine:latest

WORKDIR /app

COPY --from=build /app/incidents-backend/incidents-backend .

EXPOSE 8080
EXPOSE 50051
CMD ["./incidents-backend"]
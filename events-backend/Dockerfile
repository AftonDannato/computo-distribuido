FROM golang:1.26-alpine AS build

WORKDIR /app

COPY proto_gen ./proto_gen
COPY events-backend ./events-backend
COPY kafka/kafka_events ./kafka/kafka_events
COPY kafka/kafkax ./kafka/kafkax

WORKDIR /app/events-backend

RUN go mod download
RUN go build -o events-backend .


FROM alpine:latest

WORKDIR /app

COPY --from=build /app/events-backend/events-backend .

EXPOSE 50051
EXPOSE 8080
CMD ["./events-backend"]
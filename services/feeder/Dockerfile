FROM golang:1.26-alpine AS build
WORKDIR /build
COPY go.* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /feeder ./cmd/feeder

FROM alpine:3.22
RUN apk add --no-cache curl ca-certificates
COPY --from=build /feeder /feeder
USER 65532:65532
EXPOSE 6000
ENTRYPOINT ["/feeder"]

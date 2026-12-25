FROM golang:1.26-alpine AS build
WORKDIR /build
COPY go.* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /provisioner ./cmd/provisioner

FROM alpine:3.22
RUN apk add --no-cache ca-certificates
ENV NODE_ENV=production
WORKDIR /app
COPY --from=build /provisioner /provisioner
USER 65532:65532
EXPOSE 3000 3001
ENTRYPOINT ["/provisioner"]

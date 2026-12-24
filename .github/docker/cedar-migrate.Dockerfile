# Use the repository context because the service's .dockerignore excludes tools.
FROM docker.io/library/golang:1.26-alpine AS build
WORKDIR /app
COPY keycloak-authz-cedar/go.mod keycloak-authz-cedar/go.sum ./
RUN go mod download
COPY keycloak-authz-cedar/tools/migrate ./tools/migrate
RUN CGO_ENABLED=0 go build -trimpath -o /migrate ./tools/migrate

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /migrate /migrate
USER 65532:65532
ENTRYPOINT ["/migrate"]

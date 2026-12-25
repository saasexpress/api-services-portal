ARG PG_VERSION=14
FROM golang:1.26-alpine AS build
WORKDIR /build
COPY services/backend/go.* ./
RUN go mod download
COPY services/backend/ .
RUN CGO_ENABLED=0 go build -p 2 -trimpath -o /out/ ./cmd/...

FROM golang:1.26-alpine AS migrate-build
WORKDIR /build
COPY tools/migrate/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/migrate .

FROM postgres:${PG_VERSION} AS migration
COPY --from=migrate-build /out/migrate /usr/local/bin/migrate
USER postgres
ENTRYPOINT ["/usr/local/bin/migrate"]
CMD []

FROM alpine:3.22
COPY --from=build /out/portal /portal
COPY services/authz/graphql-whitelist /queries
ENV QUERY_DIR=/queries
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/portal"]

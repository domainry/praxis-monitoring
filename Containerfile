FROM node:24-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --ignore-scripts
COPY frontend/ ./
RUN npm run build

FROM golang:1.27.5-alpine AS backend
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend /src/backend/internal/httpapi/frontendmodule/assets/ ./internal/httpapi/frontendmodule/assets/
RUN install -d -m 0700 -o 10001 -g 10001 /rootfs/var/lib/praxis-monitoring \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/praxis-monitoring ./cmd/runtime \
    && ln -s praxis-monitoring /out/praxis-prometheus-scraper

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=backend /rootfs/var/lib /var/lib
COPY --from=backend /out/praxis-monitoring /usr/local/bin/praxis-monitoring
COPY --from=backend /out/praxis-prometheus-scraper /usr/local/bin/praxis-prometheus-scraper
COPY deploy/observability/ /usr/share/praxis-monitoring/observability/
USER 10001:10001
WORKDIR /var/lib/praxis-monitoring
ENV DATABASE_DRIVER=postgres
EXPOSE 31951
ENTRYPOINT ["/usr/local/bin/praxis-monitoring"]
HEALTHCHECK --interval=10s --timeout=2s --retries=6 CMD ["/usr/local/bin/praxis-monitoring", "--healthcheck", "http://127.0.0.1:31951/ready"]

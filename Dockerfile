FROM golang:1.22 AS b
WORKDIR /s
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /api ./cmd/api && CGO_ENABLED=0 go build -o /reindex ./cmd/reindex

FROM gcr.io/distroless/static
COPY --from=b /api /api
COPY --from=b /reindex /reindex
ENTRYPOINT ["/api"]
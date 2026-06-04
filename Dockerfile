FROM golang:1.25-bookworm AS build
ENV PATH="/usr/local/go/bin:${PATH}"
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/drafttrace-api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/drafttrace-api /app/drafttrace-api
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/drafttrace-api"]

FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY app.go .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /simplemark .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /simplemark /app/simplemark
COPY templates /app/templates
COPY static /app/static
COPY templates/index.html /app/index.html

ENV DATA_DIR=/data HOST_URL= PORT=8090
VOLUME ["/data"]
EXPOSE 8090
CMD ["/app/simplemark"]

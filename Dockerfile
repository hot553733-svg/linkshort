FROM golang:1.22-alpine AS build
WORKDIR /src
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -o /out/linkshort ./cmd/server

FROM alpine:3.20
RUN adduser -D app && mkdir /data && chown app /data
USER app
COPY --from=build /out/linkshort /usr/local/bin/linkshort
ENV HTTP_ADDR=:8080 VISIT_LOG_PATH=/data/visits.log
EXPOSE 8080
CMD ["linkshort"]

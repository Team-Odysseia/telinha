FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/telinha ./cmd/telinha

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/telinha /telinha
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/telinha"]

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /juiz .

FROM scratch
COPY --from=build /juiz /juiz
COPY problemas /problemas
USER 65534:65534
ENTRYPOINT ["/juiz"]

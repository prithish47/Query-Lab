FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY static ./static
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /querylab .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /querylab /querylab
USER 65532:65532
EXPOSE 8000
ENTRYPOINT ["/querylab"]
CMD ["serve","--addr","0.0.0.0:8000"]

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -o /credential-provider-aws ./cmd/credential-provider-aws

FROM gcr.io/distroless/static:nonroot
COPY --from=build /credential-provider-aws /credential-provider-aws
USER 65532:65532
ENTRYPOINT ["/credential-provider-aws"]

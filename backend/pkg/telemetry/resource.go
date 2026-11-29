package telemetry

import (
	"fmt"
	"os"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

func newResource() (*resource.Resource, error) {
	attrs := []attribute.KeyValue{
		semconv.ServiceName(envOr("SERVICE_NAME", "ownstall-api")),
		attribute.String("environment", envOr("ENVIRONMENT", "development")),
	}
	if version := os.Getenv("APP_VERSION"); version != "" {
		attrs = append(attrs, semconv.ServiceVersion(version))
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(resource.Default().SchemaURL(), attrs...),
	)
	if err != nil {
		return nil, fmt.Errorf("build resource: %w", err)
	}
	return res, nil
}

package events

import "context"

// Publisher publishes domain events to a message bus. The default implementation
// is a no-op so services run without a broker during local development.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

type noopPublisher struct{}

// NewNoopPublisher returns a Publisher that discards every event.
func NewNoopPublisher() Publisher { return noopPublisher{} }

func (noopPublisher) Publish(context.Context, string, any) error { return nil }

// fromEnv is replaced by a messaging provider file (bus_<provider>.go) when a
// provider is enabled with `gokub enable messaging <provider>`. It returns a
// live publisher and true only when the broker is configured in the environment.
var fromEnv = func() (Publisher, bool) { return nil, false }

// NewPublisherFromEnvOrNoop returns a broker-backed publisher when a messaging
// provider is enabled and configured, otherwise a no-op publisher.
func NewPublisherFromEnvOrNoop() Publisher {
	if p, ok := fromEnv(); ok {
		return p
	}
	return NewNoopPublisher()
}

package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ongyoo/gokub/internal/catalog"
	"github.com/ongyoo/gokub/internal/manifest"
)

// dependencySignals maps a go.mod module prefix to the GOKUB feature it
// implies. Only direct requirements count: an indirect module is pulled in by
// another library and says nothing about what the project uses.
var dependencySignals = []struct {
	prefix  string
	feature string
}{
	{"github.com/redis/go-redis", "redis"},
	{"github.com/go-redis/redis", "redis"},
	{"github.com/gomodule/redigo", "redis"},
	{"github.com/segmentio/kafka-go", "kafka"},
	{"github.com/IBM/sarama", "kafka"},
	{"github.com/Shopify/sarama", "kafka"},
	{"github.com/confluentinc/confluent-kafka-go", "kafka"},
	{"github.com/twmb/franz-go", "kafka"},
	{"github.com/rabbitmq/amqp091-go", "rabbitmq"},
	{"github.com/streadway/amqp", "rabbitmq"},
	{"github.com/nats-io/nats.go", "nats"},
	{"go.mongodb.org/mongo-driver", "mongodb"},
	{"github.com/jackc/pgx", "postgres"},
	{"github.com/lib/pq", "postgres"},
	{"gorm.io/driver/postgres", "postgres"},
	{"go.opentelemetry.io/otel", "otel"},
	{"github.com/robfig/cron", "cron"},
	{"github.com/go-co-op/gocron", "cron"},
	{"github.com/gorilla/websocket", "websocket"},
	{"github.com/coder/websocket", "websocket"},
	{"nhooyr.io/websocket", "websocket"},
	{"google.golang.org/grpc", "grpc"},
}

// manifestDrift lists features whose libraries are direct dependencies in
// go.mod but which .gokub.yaml does not record. Drift misleads every tool that
// reads the manifest (status, context, AI rules), so doctor surfaces it.
func manifestDrift(root string, m manifest.Manifest) []string {
	content, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil
	}
	recorded := map[string]bool{m.Database: true, m.Messaging: true}
	for _, feature := range m.Features {
		recorded[strings.SplitN(feature, ":", 2)[0]] = true
	}
	missing := map[string]bool{}
	for _, module := range directRequires(string(content)) {
		for _, signal := range dependencySignals {
			if module == signal.prefix || strings.HasPrefix(module, signal.prefix+"/") {
				if !recorded[signal.feature] {
					missing[signal.feature] = true
				}
			}
		}
	}
	out := make([]string, 0, len(missing))
	for feature := range missing {
		out = append(out, feature)
	}
	sort.Strings(out)
	return out
}

// driftResult turns drift into a doctor check with the command that fixes it.
func driftResult(root string, m manifest.Manifest) Result {
	missing := manifestDrift(root, m)
	if len(missing) == 0 {
		return Result{Name: "manifest matches go.mod", OK: true, Info: "ok"}
	}
	hints := make([]string, 0, len(missing))
	for _, feature := range missing {
		capability := catalog.Features[feature].Capability
		hints = append(hints, fmt.Sprintf("%s (gokub enable %s %s --manifest-only)", feature, capability, feature))
	}
	return Result{
		Name:    "manifest matches go.mod",
		OK:      true,
		Warning: true,
		Info:    "go.mod uses " + strings.Join(missing, ", ") + " but .gokub.yaml does not record it; record with: " + strings.Join(hints, "; "),
	}
}

// directRequires returns module paths required directly (not "// indirect")
// in a go.mod file, from both single-line and block require forms.
func directRequires(content string) []string {
	var modules []string
	inBlock := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		indirect := strings.Contains(line, "// indirect")
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case inBlock && line == ")":
			inBlock = false
			continue
		case line == "require (":
			inBlock = true
			continue
		case strings.HasPrefix(line, "require "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		case !inBlock:
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && !indirect {
			modules = append(modules, fields[0])
		}
	}
	return modules
}

package generator

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	gokub "github.com/ongyoo/gokub"
	"github.com/ongyoo/gokub/internal/agentskills"
	"github.com/ongyoo/gokub/internal/manifest"
	"github.com/ongyoo/gokub/internal/projectmeta"
)

// requestTypeName returns the request DTO name for a domain type, e.g. Product
// becomes productRequest.
func requestTypeName(typeName string) string {
	if typeName == "" {
		return "request"
	}
	return strings.ToLower(typeName[:1]) + typeName[1:] + "Request"
}

// generateEncryptionKey returns a base64-encoded random 32-byte AES key.
func generateEncryptionKey() string {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(key)
}

// tick returns a raw backtick for embedding Go struct tags in template strings.
const tick = "`"

// supportedFrameworks lists the HTTP frameworks the kit generator can emit.
// "fiber" targets Fiber v3; "fiber-v2" targets Fiber v2.
var supportedFrameworks = []string{"gin", "fiber", "fiber-v2", "echo"}

func normalizeFramework(framework string) string {
	for _, candidate := range supportedFrameworks {
		if framework == candidate {
			return framework
		}
	}
	return "gin"
}

// normalizeDatabase reduces the manifest database to a data-layer choice:
// mongodb (mongo driver), pgx (pgx pool + SQL), or postgres (gorm).
func normalizeDatabase(database string) string {
	switch database {
	case "none":
		return "none"
	case "mongodb":
		return "mongodb"
	case "pgx":
		return "pgx"
	default:
		return "postgres"
	}
}

// databaseDir is the pkg/database subdirectory for a database.
func databaseDir(database string) string {
	switch database {
	case "mongodb":
		return "mongodb"
	case "pgx":
		return "postgres"
	default:
		return "postgresql"
	}
}

// dbOpenArgs is the argument expression passed to db.Open in the service main.
func dbOpenArgs(database string) string {
	if database == "mongodb" {
		return "cfg.DatabaseDSN(), cfg.DatabaseName()"
	}
	return "cfg.DatabaseDSN()"
}

// serviceName returns the cmd entrypoint directory for the project, matching the
// roomkub-api-v2 convention of cmd/<name>-service.
func serviceName(name string) string { return name + "-service" }

// newKitProject generates a production-ready service using the roomkub-api-v2
// layout: a flat internal/<domain> module (handler, service, repository, router,
// model), shared pkg/* packages, an internal/app composition layer, and a single
// cmd/<name>-service entrypoint wired to the selected HTTP framework.
func newKitProject(root string, m manifest.Manifest) error {
	m.Framework = normalizeFramework(m.Framework)
	m.Style = "monolith"
	domain := "example"
	typeName := "Example"
	service := serviceName(m.Name)
	database := normalizeDatabase(m.Database)
	fields := defaultFields()
	encryptionKey := generateEncryptionKey()

	target := filepath.Join(root, m.Name)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("target %s already exists", target)
	} else if !os.IsNotExist(err) {
		return err
	}

	hasDB := database != "none"

	dirs := []string{
		"cmd/" + service,
		"config",
		"internal/app/events",
		"internal/" + domain,
		"pkg/api",
		"pkg/crypto",
		"pkg/error",
		"pkg/httpserver/" + m.Framework,
		"pkg/middleware/" + m.Framework,
		"pkg/utils",
		"pkg/validator",
		"tests",
		"docs",
		".github/workflows",
		".vscode",
		".run",
		".codex",
	}
	if hasDB {
		dirs = append(dirs, "pkg/database/"+databaseDir(database))
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(target, dir), 0o755); err != nil {
			return err
		}
	}

	files := map[string]string{
		"go.mod":                                  moduleFile(m.Module, m.GoVersion),
		"config/config.go":                        kitConfigFile(database),
		"internal/app/app.go":                     kitAppFile(service),
		"internal/app/deps.go":                    kitDepsFile(m.Module, database),
		"internal/app/events/publisher.go":        kitEventsPublisherFile(),
		"internal/app/events/contracts.go":        kitEventsContractsFile(),
		"internal/" + domain + "/model.go":        kitModelFile(domain, typeName, database, fields),
		"internal/" + domain + "/repository.go":   kitRepositoryFile(domain, typeName, database, fields),
		"internal/" + domain + "/service.go":      kitServiceFile(m.Module, domain, typeName),
		"internal/" + domain + "/service_test.go": kitServiceTestFile(domain, typeName),
		"internal/" + domain + "/handler.go":      kitHandlerFile(m.Module, m.Framework, domain, typeName, m.HandlerStyle, fields),
		"internal/" + domain + "/handler_test.go": kitHandlerTestFile(m.Framework, domain, fields),
		"internal/" + domain + "/router.go":       kitRouterFile(m.Framework, domain),
		"internal/" + domain + "/wire.go":         kitWireFile(m.Module, m.Framework, domain, typeName, database),
		"pkg/api/response.go":                     kitAPIResponseFile(),
		"pkg/swagger/swagger.go":                  kitSwaggerFile(),
		"docs/swagger.json":                       kitSwaggerSpec(m.Name),
		"pkg/crypto/crypto.go":                    kitCryptoFile(),
		"pkg/error/error.go":                      kitErrorFile(),
		"pkg/database/" + databaseDir(database) + "/" + databaseDir(database) + ".go": kitDatabaseFile(database),
		"pkg/utils/utils.go":                               kitUtilsFile(),
		"pkg/validator/validator.go":                       kitValidatorFile(),
		"pkg/httpserver/" + m.Framework + "/http.go":       kitHTTPServerFile(m.Module, m.Framework),
		"pkg/middleware/" + m.Framework + "/middleware.go": kitMiddlewareFile(m.Framework),
		"cmd/" + service + "/main.go":                      kitMainFile(m.Module, m.Framework, domain, database),
		"tests/README.md":                                  "# Tests\n\nIntegration and acceptance tests live here. Unit tests sit next to the code they cover under `internal/`.\n",
		"README.md":                                        kitReadmeFile(m, service, domain),
		"Makefile":                                         kitMakefile(service, database),
		"Dockerfile":                                       kitDockerfile(service, m.GoVersion),
		"docker-compose.yml":                               kitComposeFile(m.Name, database),
		".env.example":                                     kitEnvFile(m.Name, m.Messaging, "", database),
		".env":                                             kitEnvFile(m.Name, m.Messaging, encryptionKey, database),
		".gitignore":                                       gitignore(),
		".dockerignore":                                    dockerignore(),
		".golangci.yml":                                    kitGolangciFile(),
		".github/workflows/ci.yml":                         ciFile(ciGoVersion(m)),
		".vscode/launch.json":                              kitVSCodeFile(service),
		".vscode/tasks.json":                               vscodeTasksFile(),
		".run/GOKUB.run.xml":                               kitJetBrainsFile(m, service),
	}
	for name, content := range agentFilesFor(m) {
		files[name] = content
	}
	if !hasDB {
		delete(files, "pkg/database/"+databaseDir(database)+"/"+databaseDir(database)+".go")
		delete(files, "docker-compose.yml")
	}
	if m.HandlerStyle == "result" {
		files["pkg/result/result.go"] = kitResultFile()
	}
	for name, content := range files {
		if err := writeNew(filepath.Join(target, name), content); err != nil {
			return err
		}
	}

	if logo, err := gokub.Assets.ReadFile("gokub_logo.png"); err == nil {
		if err := writeNewBytes(filepath.Join(target, "docs", "gokub_logo.png"), logo); err != nil {
			return err
		}
	}
	if provider := agentProvider(m); provider != "none" {
		if _, err := agentskills.Install(target, provider, false); err != nil {
			return err
		}
	}
	if err := manifest.Write(filepath.Join(target, manifest.FileName), m); err != nil {
		return err
	}
	if err := projectmeta.WriteMarker(target, gokub.Version, m); err != nil {
		return err
	}
	if isMessagingProvider(m.Messaging) {
		if err := wireMessaging(target, m.Messaging); err != nil {
			return err
		}
	}
	if err := writeCRUDMigration(target, database, domain, fields); err != nil {
		return err
	}
	if err := TidyModule(target); err != nil {
		return fmt.Errorf("resolve dependencies: %w", err)
	}
	return nil
}

// TidyModule runs `go mod tidy` in root unless GOKUB_SKIP_INSTALL=1.
func TidyModule(root string) error {
	if os.Getenv("GOKUB_SKIP_INSTALL") == "1" {
		return nil
	}
	command := exec.Command("go", "mod", "tidy")
	command.Dir = root
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

// agentProvider returns the AI-agent provider to install, defaulting to all.
func agentProvider(m manifest.Manifest) string {
	if m.Agents == "" {
		return "all"
	}
	return m.Agents
}

// agentFilesFor returns the top-level AI guidance files to write for the chosen
// provider. Skill files are installed separately via agentskills.
func agentFilesFor(m manifest.Manifest) map[string]string {
	files := map[string]string{}
	switch agentProvider(m) {
	case "none":
		// no AI guidance files
	case "codex":
		files["AGENTS.md"] = agentsFile(m)
		files[".codex/config.toml"] = codexConfigFile()
	case "claude":
		files["CLAUDE.md"] = claudeFile(m)
		files[".mcp.json"] = mcpConfigFile()
	case "copilot", "gemini":
		// instruction and skill files are installed via agentskills
	default: // all
		files["AGENTS.md"] = agentsFile(m)
		files["CLAUDE.md"] = claudeFile(m)
		files[".codex/config.toml"] = codexConfigFile()
		files[".mcp.json"] = mcpConfigFile()
	}
	return files
}

func kitConfigFile(database string) string {
	if database == "none" {
		return kitNoneConfigFile()
	}
	if database == "mongodb" {
		return kitMongoConfigFile()
	}
	return `package config

import (
	"fmt"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/sirupsen/logrus"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv   string ` + tick + `envconfig:"APP_ENV" default:"local"` + tick + `
	Port     string ` + tick + `envconfig:"PORT" default:"8080"` + tick + `
	LogLevel string ` + tick + `envconfig:"LOG_LEVEL" default:"debug"` + tick + `

	// Set DATABASE_URL to override, or configure the DB_* pieces below.
	DatabaseURL string ` + tick + `envconfig:"DATABASE_URL"` + tick + `
	DBHost      string ` + tick + `envconfig:"DB_HOST" default:"localhost"` + tick + `
	DBPort      string ` + tick + `envconfig:"DB_PORT" default:"5432"` + tick + `
	DBUser      string ` + tick + `envconfig:"DB_USER" default:"app"` + tick + `
	DBPassword  string ` + tick + `envconfig:"DB_PASSWORD" default:"app"` + tick + `
	DBName      string ` + tick + `envconfig:"DB_NAME" default:"app"` + tick + `
	DBSSLMode   string ` + tick + `envconfig:"DB_SSLMODE" default:"disable"` + tick + `
}

// DatabaseDSN returns DATABASE_URL when set, otherwise a DSN assembled from the
// individual DB_* variables so each piece can be configured separately.
func (c Config) DatabaseDSN() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName, c.DBSSLMode)
}

// Load reads configuration from a local .env file (when present) and the
// environment, then configures logging.
func Load() Config {
	// Best-effort: load .env for local development. Real environment variables
	// always take precedence and a missing file is not an error.
	_ = godotenv.Load()
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		logrus.Fatalf("load config: %v", err)
	}
	if level, err := logrus.ParseLevel(cfg.LogLevel); err == nil {
		logrus.SetLevel(level)
	}
	return cfg
}
`
}

func kitMongoConfigFile() string {
	return `package config

import (
	"fmt"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/sirupsen/logrus"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv   string ` + tick + `envconfig:"APP_ENV" default:"local"` + tick + `
	Port     string ` + tick + `envconfig:"PORT" default:"8080"` + tick + `
	LogLevel string ` + tick + `envconfig:"LOG_LEVEL" default:"debug"` + tick + `

	// Set DATABASE_URL to override, or configure the DB_* pieces below.
	DatabaseURL string ` + tick + `envconfig:"DATABASE_URL"` + tick + `
	DBHost      string ` + tick + `envconfig:"DB_HOST" default:"localhost"` + tick + `
	DBPort      string ` + tick + `envconfig:"DB_PORT" default:"27017"` + tick + `
	DBUser      string ` + tick + `envconfig:"DB_USER"` + tick + `
	DBPassword  string ` + tick + `envconfig:"DB_PASSWORD"` + tick + `
	DBName      string ` + tick + `envconfig:"DB_NAME" default:"app"` + tick + `
}

// DatabaseDSN returns DATABASE_URL when set, otherwise a URI assembled from the
// individual DB_* variables so each piece can be configured separately.
func (c Config) DatabaseDSN() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	auth := ""
	if c.DBUser != "" {
		auth = fmt.Sprintf("%s:%s@", c.DBUser, c.DBPassword)
	}
	return fmt.Sprintf("mongodb://%s%s:%s", auth, c.DBHost, c.DBPort)
}

// DatabaseName returns the MongoDB database to use.
func (c Config) DatabaseName() string { return c.DBName }

// Load reads configuration from a local .env file (when present) and the
// environment, then configures logging.
func Load() Config {
	// Best-effort: load .env for local development. Real environment variables
	// always take precedence and a missing file is not an error.
	_ = godotenv.Load()
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		logrus.Fatalf("load config: %v", err)
	}
	if level, err := logrus.ParseLevel(cfg.LogLevel); err == nil {
		logrus.SetLevel(level)
	}
	return cfg
}
`
}

func kitAppFile(service string) string {
	return fmt.Sprintf(`package app

// Name identifies the service in logs, metrics, and traces.
const Name = %q
`, service)
}

func kitEventsPublisherFile() string {
	return `package events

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
// provider is enabled with ` + "`gokub enable messaging <provider>`" + `. It returns a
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
`
}

// kitRabbitBusFile returns a RabbitMQ-backed publisher that registers itself as
// the environment factory. Named bus_rabbitmq.go so it can be swapped by other
// providers.
func kitRabbitBusFile() string {
	return `package events

import (
	"context"
	"encoding/json"
	"os"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/sirupsen/logrus"
)

func init() {
	fromEnv = func() (Publisher, bool) {
		url := os.Getenv("RABBITMQ_URL")
		if url == "" {
			return nil, false
		}
		publisher, err := newRabbitPublisher(url, os.Getenv("RABBITMQ_EXCHANGE"))
		if err != nil {
			logrus.Warnf("rabbitmq unavailable, using no-op publisher: %v", err)
			return nil, false
		}
		return publisher, true
	}
}

type rabbitPublisher struct {
	conn     *amqp.Connection
	channel  *amqp.Channel
	exchange string
}

func newRabbitPublisher(url, exchange string) (*rabbitPublisher, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	channel, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if exchange != "" {
		if err := channel.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
			_ = channel.Close()
			_ = conn.Close()
			return nil, err
		}
	}
	return &rabbitPublisher{conn: conn, channel: channel, exchange: exchange}, nil
}

func (p *rabbitPublisher) Publish(ctx context.Context, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.channel.PublishWithContext(ctx, p.exchange, topic, false, false, amqp.Publishing{
		ContentType: "application/json",
		Body:        body,
	})
}

// Close releases the channel and connection.
func (p *rabbitPublisher) Close() error {
	_ = p.channel.Close()
	return p.conn.Close()
}
`
}

// kitKafkaBusFile returns a Kafka-backed publisher (franz-go) that registers
// itself as the environment factory when KAFKA_BROKERS is set.
func kitKafkaBusFile() string {
	return `package events

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/twmb/franz-go/pkg/kgo"
)

func init() {
	fromEnv = func() (Publisher, bool) {
		brokers := os.Getenv("KAFKA_BROKERS")
		if brokers == "" {
			return nil, false
		}
		publisher, err := newKafkaPublisher(strings.Split(brokers, ","))
		if err != nil {
			logrus.Warnf("kafka unavailable, using no-op publisher: %v", err)
			return nil, false
		}
		return publisher, true
	}
}

type kafkaPublisher struct {
	client *kgo.Client
}

func newKafkaPublisher(brokers []string) (*kafkaPublisher, error) {
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		return nil, err
	}
	return &kafkaPublisher{client: client}, nil
}

func (p *kafkaPublisher) Publish(ctx context.Context, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.client.ProduceSync(ctx, &kgo.Record{Topic: topic, Value: body}).FirstErr()
}

// Close releases the Kafka client.
func (p *kafkaPublisher) Close() { p.client.Close() }
`
}

// kitNatsBusFile returns a NATS-backed publisher that registers itself as the
// environment factory when NATS_URL is set.
func kitNatsBusFile() string {
	return `package events

import (
	"context"
	"encoding/json"
	"os"

	"github.com/nats-io/nats.go"
	"github.com/sirupsen/logrus"
)

func init() {
	fromEnv = func() (Publisher, bool) {
		url := os.Getenv("NATS_URL")
		if url == "" {
			return nil, false
		}
		publisher, err := newNatsPublisher(url)
		if err != nil {
			logrus.Warnf("nats unavailable, using no-op publisher: %v", err)
			return nil, false
		}
		return publisher, true
	}
}

type natsPublisher struct {
	conn *nats.Conn
}

func newNatsPublisher(url string) (*natsPublisher, error) {
	conn, err := nats.Connect(url)
	if err != nil {
		return nil, err
	}
	return &natsPublisher{conn: conn}, nil
}

func (p *natsPublisher) Publish(_ context.Context, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.conn.Publish(topic, body)
}

// Close drains and closes the NATS connection.
func (p *natsPublisher) Close() { p.conn.Close() }
`
}

// messagingProviders lists providers that wire the internal/app/events bus.
var messagingProviders = []string{"rabbitmq", "kafka", "nats"}

func isMessagingProvider(name string) bool {
	for _, provider := range messagingProviders {
		if provider == name {
			return true
		}
	}
	return false
}

func messagingBusContent(provider string) (string, error) {
	switch provider {
	case "rabbitmq":
		return kitRabbitBusFile(), nil
	case "kafka":
		return kitKafkaBusFile(), nil
	case "nats":
		return kitNatsBusFile(), nil
	default:
		return "", fmt.Errorf("unknown messaging provider %q", provider)
	}
}

// wireMessaging writes the events bus file for provider, removing any other
// provider's bus file so exactly one environment factory is active.
func wireMessaging(root, provider string) error {
	eventsDir := filepath.Join(root, "internal", "app", "events")
	if _, err := os.Stat(eventsDir); err != nil {
		return fmt.Errorf("messaging requires a GOKUB kit project with internal/app/events: %w", err)
	}
	content, err := messagingBusContent(provider)
	if err != nil {
		return err
	}
	UnwireMessaging(root)
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(eventsDir, "bus_"+provider+".go"), []byte(content), 0o644)
}

// UnwireMessaging removes any generated messaging bus file.
func UnwireMessaging(root string) {
	eventsDir := filepath.Join(root, "internal", "app", "events")
	for _, provider := range messagingProviders {
		_ = os.Remove(filepath.Join(eventsDir, "bus_"+provider+".go"))
	}
}

func kitEventsContractsFile() string {
	return `package events

// Domain event topics published by the example module.
const (
	TopicExampleCreated = "example.created"
	TopicExampleUpdated = "example.updated"
	TopicExampleDeleted = "example.deleted"
)
`
}

func kitModelFile(pkg, typeName, database string, fields []Field) string {
	idTag := "json:\"id\" gorm:\"type:uuid;primaryKey\""
	createdTag := "json:\"createdAt\""
	updatedTag := "json:\"updatedAt\""
	if database == "pgx" {
		idTag = "json:\"id\""
	}
	if database == "mongodb" {
		idTag = "json:\"id\" bson:\"_id,omitempty\""
		createdTag = "json:\"createdAt\" bson:\"createdAt\""
		updatedTag = "json:\"updatedAt\" bson:\"updatedAt\""
	}
	return fmt.Sprintf(`package %[1]s

import "time"

// %[2]s is the domain entity persisted by this module.
type %[2]s struct {
	ID string `+tick+`%[4]s`+tick+`
%[5]s
	CreatedAt time.Time `+tick+`%[6]s`+tick+`
	UpdatedAt time.Time `+tick+`%[7]s`+tick+`
}

// Query captures listing, filtering, and pagination options.
type Query struct {
	Page     int
	PageSize int
	Search   string
}

// %[3]s is the validated write payload for create and update handlers.
type %[3]s struct {
%[8]s
}
`, pkg, typeName, requestTypeName(typeName), idTag, modelFieldLines(fields, database), createdTag, updatedTag, requestFieldLines(fields))
}

func kitRepositoryFile(pkg, typeName, database string, fields []Field) string {
	if database == "none" {
		return kitNoneRepositoryFile(pkg, typeName, fields)
	}
	if database == "mongodb" {
		return kitMongoRepositoryFile(pkg, typeName, fields)
	}
	if database == "pgx" {
		return kitPgxRepositoryFile(pkg, typeName, fields)
	}
	searchGorm := ""
	if col := searchColumn(fields); col != "" {
		searchGorm = "if q.Search != \"\" {\n\t\ttx = tx.Where(\"" + col + " ILIKE ?\", \"%\"+q.Search+\"%\")\n\t}"
	}
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// ErrNotFound is returned when a %[2]s does not exist.
var ErrNotFound = errors.New("%[1]s not found")

// Repository is the persistence port for %[2]s entities.
type Repository interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]%[2]s, int64, error)
	Create(ctx context.Context, item *%[2]s) error
	Get(ctx context.Context, id string) (*%[2]s, error)
	Update(ctx context.Context, id string, updates map[string]any) (*%[2]s, error)
	Delete(ctx context.Context, id string) error
}

type repository struct {
	db *gorm.DB
}

// NewRepository returns a gorm-backed Repository.
func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

func (r *repository) AutoMigrate(ctx context.Context) error {
	return r.db.WithContext(ctx).AutoMigrate(&%[2]s{})
}

func (r *repository) List(ctx context.Context, q Query) ([]%[2]s, int64, error) {
	tx := r.db.WithContext(ctx).Model(&%[2]s{})
	%[3]s
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []%[2]s
	if err := tx.Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *repository) Create(ctx context.Context, item *%[2]s) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *repository) Get(ctx context.Context, id string) (*%[2]s, error) {
	var item %[2]s
	if err := r.db.WithContext(ctx).First(&item, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &item, nil
}

func (r *repository) Update(ctx context.Context, id string, updates map[string]any) (*%[2]s, error) {
	item, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
%[4]s
	item.UpdatedAt = time.Now().UTC()
	if err := r.db.WithContext(ctx).Save(item).Error; err != nil {
		return nil, err
	}
	return item, nil
}

func (r *repository) Delete(ctx context.Context, id string) error {
	tx := r.db.WithContext(ctx).Delete(&%[2]s{}, "id = ?", id)
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
`, pkg, typeName, searchGorm, pgxApplyMap(fields))
}

func kitMongoRepositoryFile(pkg, typeName string, fields []Field) string {
	autoMigrate := "return nil"
	searchMongo := ""
	if col := searchColumn(fields); col != "" {
		autoMigrate = "_, err := r.col.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: \"" + col + "\", Value: 1}}})\n\treturn err"
		searchMongo = "if q.Search != \"\" {\n\t\tfilter[\"" + col + "\"] = bson.M{\"$regex\": regexp.QuoteMeta(q.Search), \"$options\": \"i\"}\n\t}"
	}
	regexpImport := ""
	if searchMongo != "" {
		regexpImport = "\n\t\"regexp\""
	}
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"%[5]s
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ErrNotFound is returned when a %[2]s does not exist.
var ErrNotFound = errors.New("%[1]s not found")

// Repository is the persistence port for %[2]s entities.
type Repository interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]%[2]s, int64, error)
	Create(ctx context.Context, item *%[2]s) error
	Get(ctx context.Context, id string) (*%[2]s, error)
	Update(ctx context.Context, id string, updates map[string]any) (*%[2]s, error)
	Delete(ctx context.Context, id string) error
}

type repository struct {
	col *mongo.Collection
}

// NewRepository returns a MongoDB-backed Repository.
func NewRepository(db *mongo.Database) Repository {
	return &repository{col: db.Collection("%[1]ss")}
}

// AutoMigrate ensures indexes for the collection.
func (r *repository) AutoMigrate(ctx context.Context) error {
	%[3]s
}

func (r *repository) List(ctx context.Context, q Query) ([]%[2]s, int64, error) {
	filter := bson.M{}
	%[4]s
	total, err := r.col.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	opts := options.Find().SetSkip(int64((q.Page - 1) * q.PageSize)).SetLimit(int64(q.PageSize))
	cursor, err := r.col.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)
	items := []%[2]s{}
	if err := cursor.All(ctx, &items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *repository) Create(ctx context.Context, item *%[2]s) error {
	_, err := r.col.InsertOne(ctx, item)
	return err
}

func (r *repository) Get(ctx context.Context, id string) (*%[2]s, error) {
	var item %[2]s
	if err := r.col.FindOne(ctx, bson.M{"_id": id}).Decode(&item); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &item, nil
}

func (r *repository) Update(ctx context.Context, id string, updates map[string]any) (*%[2]s, error) {
	item, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
%[6]s
	item.UpdatedAt = time.Now().UTC()
	if _, err := r.col.ReplaceOne(ctx, bson.M{"_id": id}, item); err != nil {
		return nil, err
	}
	return item, nil
}

func (r *repository) Delete(ctx context.Context, id string) error {
	res, err := r.col.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}
`, pkg, typeName, autoMigrate, searchMongo, regexpImport, pgxApplyMap(fields))
}

func kitPgxRepositoryFile(pkg, typeName string, fields []Field) string {
	table := pkg + "s"
	cols := pgxColumnList(fields)
	scan := pgxScanTargets(fields)
	searchCol := searchColumn(fields)

	var list string
	if searchCol != "" {
		list = `func (r *repository) List(ctx context.Context, q Query) ([]` + typeName + `, int64, error) {
	pattern := "%"
	if q.Search != "" {
		pattern = "%" + q.Search + "%"
	}
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM ` + table + ` WHERE ` + searchCol + ` ILIKE $1", pattern).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, "SELECT ` + cols + ` FROM ` + table + ` WHERE ` + searchCol + ` ILIKE $1 ORDER BY created_at DESC OFFSET $2 LIMIT $3", pattern, (q.Page-1)*q.PageSize, q.PageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []` + typeName + `{}
	for rows.Next() {
		var item ` + typeName + `
		if err := rows.Scan(` + scan + `); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}`
	} else {
		list = `func (r *repository) List(ctx context.Context, q Query) ([]` + typeName + `, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM ` + table + `").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, "SELECT ` + cols + ` FROM ` + table + ` ORDER BY created_at DESC OFFSET $1 LIMIT $2", (q.Page-1)*q.PageSize, q.PageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []` + typeName + `{}
	for rows.Next() {
		var item ` + typeName + `
		if err := rows.Scan(` + scan + `); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}`
	}

	create := `func (r *repository) Create(ctx context.Context, item *` + typeName + `) error {
	_, err := r.pool.Exec(ctx, "INSERT INTO ` + table + ` (` + cols + `) VALUES (` + pgxPlaceholders(fields) + `)", ` + pgxInsertArgs(fields) + `)
	return err
}`

	get := `func (r *repository) Get(ctx context.Context, id string) (*` + typeName + `, error) {
	var item ` + typeName + `
	err := r.pool.QueryRow(ctx, "SELECT ` + cols + ` FROM ` + table + ` WHERE id = $1", id).Scan(` + scan + `)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &item, nil
}`

	update := `func (r *repository) Update(ctx context.Context, id string, updates map[string]any) (*` + typeName + `, error) {
	item, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
` + pgxApplyMap(fields) + `
	item.UpdatedAt = time.Now().UTC()
	if _, err := r.pool.Exec(ctx, "UPDATE ` + table + ` SET ` + pgxUpdateSet(fields) + ` WHERE id = $1", ` + pgxUpdateArgs(fields) + `); err != nil {
		return nil, err
	}
	return item, nil
}`

	return `package ` + pkg + `

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a ` + typeName + ` does not exist.
var ErrNotFound = errors.New("` + pkg + ` not found")

// Repository is the persistence port for ` + typeName + ` entities.
type Repository interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]` + typeName + `, int64, error)
	Create(ctx context.Context, item *` + typeName + `) error
	Get(ctx context.Context, id string) (*` + typeName + `, error)
	Update(ctx context.Context, id string, updates map[string]any) (*` + typeName + `, error)
	Delete(ctx context.Context, id string) error
}

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a pgx-backed Repository.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

// AutoMigrate creates the table if it does not exist.
func (r *repository) AutoMigrate(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, "CREATE TABLE IF NOT EXISTS ` + table + ` (id TEXT PRIMARY KEY, ` + sqlColumnDefs(fields) + `, created_at TIMESTAMPTZ, updated_at TIMESTAMPTZ)")
	return err
}

` + list + `

` + create + `

` + get + `

` + update + `

func (r *repository) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, "DELETE FROM ` + table + ` WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
`
}

// kitSwaggerFile returns a dependency-free package that serves the generated
// OpenAPI document and a Swagger UI page (loaded from a CDN in the browser).
func kitSwaggerFile() string {
	return `package swagger

import "os"

// SpecPath is where ` + tick + `make docs` + tick + ` (swag init) writes the OpenAPI document.
const SpecPath = "docs/swagger.json"

// Spec returns the generated OpenAPI document, or a minimal placeholder when it
// has not been generated yet. Run ` + tick + `make docs` + tick + ` to produce the full spec.
func Spec() []byte {
	if b, err := os.ReadFile(SpecPath); err == nil {
		return b
	}
	return []byte(placeholder)
}

const placeholder = ` + tick + `{"swagger":"2.0","info":{"title":"API","version":"1.0.0"},"paths":{}}` + tick + `

// Page renders Swagger UI, pointed at /swagger/doc.json.
const Page = ` + tick + `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width, initial-scale=1"/>
  <title>API Docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"/>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({ url: "/swagger/doc.json", dom_id: "#swagger-ui" });
    };
  </script>
</body>
</html>` + tick + `
`
}

// kitSwaggerSpec returns a minimal valid OpenAPI document used until `make docs`
// regenerates the real one, so /swagger/doc.json always serves something.
func kitSwaggerSpec(name string) string {
	return fmt.Sprintf(`{
  "swagger": "2.0",
  "info": {
    "title": %q,
    "version": "1.0.0",
    "description": "Run 'make docs' to regenerate this document from the code annotations."
  },
  "paths": {}
}
`, name+" API")
}

func kitServiceFile(module, pkg, typeName string) string {
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"time"

	"github.com/google/uuid"

	"%[2]s/internal/app/events"
)

//go:generate mockgen -destination=./mocks/service_mock.go -package=mocks -source=service.go Service

// Service is the business API for the %[3]s module.
type Service interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]%[3]s, int64, error)
	Create(ctx context.Context, item *%[3]s) error
	Get(ctx context.Context, id string) (*%[3]s, error)
	Update(ctx context.Context, id string, updates map[string]any) (*%[3]s, error)
	Delete(ctx context.Context, id string) error
}

type service struct {
	repo      Repository
	publisher events.Publisher
}

// NewService wires a Service to its repository and event publisher.
func NewService(repo Repository, publisher events.Publisher) Service {
	if publisher == nil {
		publisher = events.NewNoopPublisher()
	}
	return &service{repo: repo, publisher: publisher}
}

func (s *service) AutoMigrate(ctx context.Context) error { return s.repo.AutoMigrate(ctx) }

func (s *service) List(ctx context.Context, q Query) ([]%[3]s, int64, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 100 {
		q.PageSize = 20
	}
	return s.repo.List(ctx, q)
}

func (s *service) Create(ctx context.Context, item *%[3]s) error {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	if err := s.repo.Create(ctx, item); err != nil {
		return err
	}
	_ = s.publisher.Publish(ctx, "%[1]s.created", item)
	return nil
}

func (s *service) Get(ctx context.Context, id string) (*%[3]s, error) {
	return s.repo.Get(ctx, id)
}

func (s *service) Update(ctx context.Context, id string, updates map[string]any) (*%[3]s, error) {
	item, err := s.repo.Update(ctx, id, updates)
	if err == nil {
		_ = s.publisher.Publish(ctx, "%[1]s.updated", item)
	}
	return item, err
}

func (s *service) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	_ = s.publisher.Publish(ctx, "%[1]s.deleted", map[string]string{"id": id})
	return nil
}
`, pkg, module, typeName)
}

func kitServiceTestFile(pkg, typeName string) string {
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"testing"
)

// memRepository is an in-memory Repository for tests. It embeds the Repository
// interface so that adding new methods to Repository does not break this fake —
// only the methods the tests exercise are implemented; any unimplemented method
// would panic if called (it never is).
type memRepository struct {
	Repository
	items map[string]*%[2]s
}

func newMemRepository() *memRepository {
	return &memRepository{items: map[string]*%[2]s{}}
}

func (r *memRepository) AutoMigrate(context.Context) error { return nil }

func (r *memRepository) List(_ context.Context, _ Query) ([]%[2]s, int64, error) {
	out := make([]%[2]s, 0, len(r.items))
	for _, item := range r.items {
		out = append(out, *item)
	}
	return out, int64(len(out)), nil
}

func (r *memRepository) Create(_ context.Context, item *%[2]s) error {
	r.items[item.ID] = item
	return nil
}

func (r *memRepository) Get(_ context.Context, id string) (*%[2]s, error) {
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return item, nil
}

func (r *memRepository) Update(_ context.Context, id string, _ map[string]any) (*%[2]s, error) {
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return item, nil
}

func (r *memRepository) Delete(_ context.Context, id string) error {
	if _, ok := r.items[id]; !ok {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func TestServiceCreateAssignsIdentity(t *testing.T) {
	svc := NewService(newMemRepository(), nil)
	item := &%[2]s{}
	if err := svc.Create(context.Background(), item); err != nil {
		t.Fatalf("create: %%v", err)
	}
	if item.ID == "" {
		t.Fatal("expected generated identifier")
	}
	got, err := svc.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("get: %%v", err)
	}
	if got.ID != item.ID {
		t.Fatal("expected persisted item")
	}
}
`, pkg, typeName)
}

func kitAPIResponseFile() string {
	return `package api

// APIResponse is the standard success envelope.
type APIResponse[T any] struct {
	Success bool   ` + tick + `json:"success" example:"true"` + tick + `
	Message string ` + tick + `json:"message,omitempty"` + tick + `
	Result  T      ` + tick + `json:"result"` + tick + `
}

// APIMessage is a bodyless success or informational response.
type APIMessage struct {
	Success bool   ` + tick + `json:"success" example:"true"` + tick + `
	Message string ` + tick + `json:"message"` + tick + `
}

// APIError is the standard error envelope.
type APIError struct {
	Success   bool   ` + tick + `json:"success" example:"false"` + tick + `
	ErrorCode string ` + tick + `json:"errorCode" example:"NOT_FOUND"` + tick + `
	Message   string ` + tick + `json:"message" example:"not found"` + tick + `
}

// PaginatedContent wraps a page of results with pagination metadata.
type PaginatedContent[T any] struct {
	APIResponse[T]
	Total     int64 ` + tick + `json:"total"` + tick + `
	Page      int64 ` + tick + `json:"page"` + tick + `
	PerPage   int64 ` + tick + `json:"perPage"` + tick + `
	TotalPage int64 ` + tick + `json:"totalPage"` + tick + `
}
`
}

func kitErrorFile() string {
	return `package apperror

import "net/http"

// Error is a typed domain error carrying an HTTP status and stable code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e Error) Error() string { return e.Message }

// NotFound reports a missing resource.
func NotFound(message string) Error {
	return Error{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: message}
}

// BadRequest reports invalid input.
func BadRequest(message string) Error {
	return Error{Status: http.StatusBadRequest, Code: "BAD_REQUEST", Message: message}
}

// Internal reports an unexpected failure.
func Internal(message string) Error {
	return Error{Status: http.StatusInternalServerError, Code: "INTERNAL", Message: message}
}
`
}

func kitDatabaseFile(database string) string {
	if database == "mongodb" {
		return `package mongodb

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Open connects to MongoDB and returns the named application database.
func Open(uri, name string) (*mongo.Database, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		return nil, err
	}
	return client.Database(name), nil
}

// Ping verifies the database connection for readiness checks.
func Ping(database *mongo.Database) error {
	return database.Client().Ping(context.Background(), nil)
}
`
	}
	if database == "pgx" {
		return `package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects to PostgreSQL using a pgx connection pool.
func Open(dsn string) (*pgxpool.Pool, error) {
	return pgxpool.New(context.Background(), dsn)
}

// Ping verifies the database connection for readiness checks.
func Ping(pool *pgxpool.Pool) error {
	return pool.Ping(context.Background())
}
`
	}
	return `package postgresql

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Open connects to PostgreSQL using gorm.
func Open(dsn string) (*gorm.DB, error) {
	return gorm.Open(postgres.Open(dsn), &gorm.Config{})
}

// Ping verifies the database connection for readiness checks.
func Ping(database *gorm.DB) error {
	sqlDB, err := database.DB()
	if err != nil {
		return err
	}
	return sqlDB.Ping()
}
`
}

func kitCryptoFile() string {
	return `package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// EnvKey holds a base64-encoded 32-byte AES key used to encrypt values at rest.
const EnvKey = "APP_ENCRYPTION_KEY"

var (
	loadOnce sync.Once
	aead     cipher.AEAD
	loadErr  error
)

func cipherAEAD() (cipher.AEAD, error) {
	loadOnce.Do(func() {
		raw := os.Getenv(EnvKey)
		if raw == "" {
			loadErr = fmt.Errorf("%s is not set", EnvKey)
			return
		}
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			loadErr = fmt.Errorf("decode %s: %w", EnvKey, err)
			return
		}
		if len(key) != 32 {
			loadErr = fmt.Errorf("%s must decode to 32 bytes, got %d", EnvKey, len(key))
			return
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			loadErr = err
			return
		}
		aead, loadErr = cipher.NewGCM(block)
	})
	return aead, loadErr
}

// Encrypt returns a base64 AES-256-GCM ciphertext for plaintext.
func Encrypt(plaintext string) (string, error) {
	gcm, err := cipherAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt.
func Decrypt(ciphertext string) (string, error) {
	gcm, err := cipherAEAD()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, body := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// GenerateKey returns a base64-encoded random 32-byte key for ` + "`" + `APP_ENCRYPTION_KEY` + "`" + `.
func GenerateKey() (string, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// Secret is a string that is transparently encrypted at rest. Use it as a gorm
// column type for sensitive values (tokens, API keys, personal data):
//
//	type Account struct {
//	    APIKey crypto.Secret ` + "`" + `gorm:"type:text"` + "`" + `
//	}
type Secret string

// Value encrypts the secret for storage (database/sql/driver.Valuer).
func (s Secret) Value() (driver.Value, error) {
	if s == "" {
		return "", nil
	}
	return Encrypt(string(s))
}

// Scan decrypts a stored secret (sql.Scanner).
func (s *Secret) Scan(value any) error {
	if value == nil {
		*s = ""
		return nil
	}
	var enc string
	switch v := value.(type) {
	case string:
		enc = v
	case []byte:
		enc = string(v)
	default:
		return fmt.Errorf("unsupported Secret source %T", value)
	}
	if enc == "" {
		*s = ""
		return nil
	}
	plain, err := Decrypt(enc)
	if err != nil {
		return err
	}
	*s = Secret(plain)
	return nil
}

// String returns the plaintext value.
func (s Secret) String() string { return string(s) }
`
}

func kitValidatorFile() string {
	return `package validator

import (
	"errors"
	"strings"

	govalidator "github.com/go-playground/validator/v10"
)

var validate = govalidator.New(govalidator.WithRequiredStructEnabled())

// Struct validates s against its ` + "`validate`" + ` struct tags and returns a
// readable aggregated error, or nil when the value is valid.
func Struct(s any) error {
	err := validate.Struct(s)
	if err == nil {
		return nil
	}
	var fieldErrors govalidator.ValidationErrors
	if !errors.As(err, &fieldErrors) {
		return err
	}
	messages := make([]string, 0, len(fieldErrors))
	for _, fe := range fieldErrors {
		messages = append(messages, fe.Field()+" is invalid ("+fe.Tag()+")")
	}
	return errors.New("validation failed: " + strings.Join(messages, "; "))
}
`
}

func kitGolangciFile() string {
	return `run:
  timeout: 5m

linters:
  enable:
    - errcheck
    - govet
    - ineffassign
    - staticcheck
    - unused
    - misspell
    - revive

issues:
  exclude-rules:
    - path: _test\.go
      linters:
        - errcheck
`
}

func kitUtilsFile() string {
	return `package utils

import "strconv"

// Atoi parses s, returning fallback when s is empty or invalid.
func Atoi(s string, fallback int) int {
	if s == "" {
		return fallback
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return fallback
}
`
}

func kitMakefile(service, database string) string {
	if database == "none" {
		return kitMakefileNone(service)
	}
	dbService := "postgres"
	if database == "mongodb" {
		dbService = "mongo"
	}
	return fmt.Sprintf(`SCORE_MIN ?= 80

.PHONY: run dev up down logs test build fmt vet lint docs tidy migrate migrate-down migrate-new doctor score graph graph-check

run:
	go run ./cmd/%[1]s

## dev: start the database, then run the service locally
dev: up
	go run ./cmd/%[1]s

## up: start dependencies (database) in the background
up:
	docker compose up -d %[2]s

## down: stop and remove containers
down:
	docker compose down

## logs: follow container logs
logs:
	docker compose logs -f

test:
	go test -race -cover ./...

build:
	go build ./...

fmt:
	gofmt -w $$(find cmd internal pkg config -name '*.go')

vet:
	go vet ./...

lint:
	golangci-lint run ./...

## docs: generate Swagger docs from the handler annotations (needs the swag CLI)
docs:
	swag init -g cmd/%[1]s/main.go -o docs

tidy:
	go mod tidy

## migrate: apply SQL migrations (needs the golang-migrate CLI and DATABASE_URL)
migrate:
	migrate -path migrations -database "$(DATABASE_URL)" up

## migrate-down: roll back the last migration
migrate-down:
	migrate -path migrations -database "$(DATABASE_URL)" down 1

## migrate-new: create a new empty migration, e.g. make migrate-new name=add_orders
migrate-new:
	migrate create -ext sql -dir migrations -seq $(name)

doctor:
	gokub doctor

score:
	gokub score --fail-under $(SCORE_MIN)

graph:
	gokub graph

graph-check:
	gokub graph --check
`, service, dbService)
}

func kitDockerfile(service, goVersion string) string {
	return fmt.Sprintf(`FROM golang:%s-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/%s

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
`, goVersion, service)
}

func kitComposeFile(name, database string) string {
	if database == "mongodb" {
		return fmt.Sprintf(`services:
  %s:
    build: .
    env_file: .env
    ports:
      - "8080:8080"
    depends_on:
      mongo:
        condition: service_healthy
  mongo:
    image: mongo:7
    ports:
      - "27017:27017"
    healthcheck:
      test: ["CMD", "mongosh", "--quiet", "--eval", "db.adminCommand('ping')"]
      interval: 5s
      timeout: 3s
      retries: 10
`, name)
	}
	return fmt.Sprintf(`services:
  %s:
    build: .
    env_file: .env
    ports:
      - "8080:8080"
    depends_on:
      postgres:
        condition: service_healthy
  postgres:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: app
      POSTGRES_PASSWORD: app
      POSTGRES_DB: app
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U app"]
      interval: 5s
      timeout: 3s
      retries: 10
`, name)
}

func kitEnvFile(name, messaging, encryptionKey, database string) string {
	if encryptionKey == "" {
		encryptionKey = "replace-with-a-base64-encoded-32-byte-key"
	}
	databaseBlock := `# Database — set each piece, or a full DATABASE_URL to override them.
DB_HOST=localhost
DB_PORT=5432
DB_USER=app
DB_PASSWORD=app
DB_NAME=app
DB_SSLMODE=disable
# DATABASE_URL=postgres://app:app@localhost:5432/app?sslmode=disable
`
	if database == "mongodb" {
		databaseBlock = `# Database — set each piece, or a full DATABASE_URL to override them.
DB_HOST=localhost
DB_PORT=27017
DB_NAME=app
# DB_USER=
# DB_PASSWORD=
# DATABASE_URL=mongodb://localhost:27017
`
	}
	if database == "none" {
		databaseBlock = "# This project has no database (in-memory repository).\n"
	}
	base := fmt.Sprintf(`# %s
APP_ENV=local
PORT=8080
LOG_LEVEL=debug
APP_ENCRYPTION_KEY=%s
CORS_ALLOW_ORIGIN=*
# JWT signing secret for routes generated with --auth (RequireAuth).
JWT_SECRET=change-me

%s`, name, encryptionKey, databaseBlock)
	switch messaging {
	case "rabbitmq":
		base += "RABBITMQ_URL=amqp://guest:guest@localhost:5672/\nRABBITMQ_EXCHANGE=events\n"
	case "kafka":
		base += "KAFKA_BROKERS=localhost:9092\n"
	case "nats":
		base += "NATS_URL=nats://localhost:4222\n"
	}
	return base
}

func kitVSCodeFile(service string) string {
	return fmt.Sprintf(`{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "GOKUB: Run service",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/%s",
      "cwd": "${workspaceFolder}",
      "envFile": "${workspaceFolder}/.env"
    },
    {
      "name": "GOKUB: Debug current test",
      "type": "go",
      "request": "launch",
      "mode": "test",
      "program": "${fileDirname}"
    }
  ]
}
`, service)
}

func kitJetBrainsFile(m manifest.Manifest, service string) string {
	return fmt.Sprintf(`<component name="ProjectRunConfigurationManager">
  <configuration default="false" name="GOKUB: Run service" type="GoApplicationRunConfiguration" factoryName="Go Application">
    <module name="%s" />
    <working_directory value="$PROJECT_DIR$" />
    <envs>
      <env name="APP_ENV" value="local" />
      <env name="PORT" value="8080" />
    </envs>
    <kind value="PACKAGE" />
    <package value="%s/cmd/%s" />
    <method v="2" />
  </configuration>
</component>
`, m.Name, m.Module, service)
}

func kitReadmeFile(m manifest.Manifest, service, domain string) string {
	return fmt.Sprintf(`# %s

![GOKUB](docs/gokub_logo.png)

Production-ready %s service generated by GOKUB.

## Stack

- HTTP framework: **%s**
- Persistence: **gorm + PostgreSQL**
- Config: **envconfig**
- Logging: **logrus**

## Start

A ready-to-run `+"`.env`"+` is generated (and git-ignored). Adjust it as needed.

`+"```bash"+`
docker compose up -d postgres
go mod download
make test
make run
`+"```"+`

## Structure

`+"```text"+`
cmd/%s/            service entrypoint and wiring
config/            environment configuration
internal/%s/       domain: model, repository, service, handler, router
internal/app/      composition and event contracts
pkg/api/           response envelopes
pkg/crypto/        AES-256-GCM helpers and encrypted Secret column type
pkg/database/      gorm database adapters
pkg/error/         typed domain errors
pkg/httpserver/    framework server bootstrap and graceful shutdown
pkg/middleware/    logging, recovery, and secure headers
pkg/utils/         small shared helpers
`+"```"+`

## Health

`+"```bash"+`
curl http://localhost:8080/health/live
curl http://localhost:8080/health/ready
`+"```"+`

## API Docs

Swagger UI is served at `+"`/swagger`"+` (spec at `+"`/swagger/doc.json`"+`). Run
`+"`make docs`"+` to regenerate `+"`docs/swagger.json`"+` from the handler annotations.

`+"```bash"+`
make docs && open http://localhost:8080/swagger
`+"```"+`

## AI Agents and MCP

Codex reads `+"`.codex/config.toml`"+`; Claude-compatible clients read `+"`.mcp.json`"+`.
Both launch `+"`gokub mcp serve`"+` and expose typed project tools.
`, m.Name, m.Style, m.Framework, service, domain)
}

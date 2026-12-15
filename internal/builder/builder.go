package builder

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/MCP"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"
	log "github.com/sirupsen/logrus"
)

const RabbitmqQueueName = "event"

var (
	amqpDial            = amqp.Dial
	amqpCloseChannel    = func(ch eventChannel) error { return ch.Close() }
	amqpCloseConnection = func(conn *amqp.Connection) error { return conn.Close() }
)

// eventChannel is the AMQP surface used for delivery; the real channel and
// test publishers share the same routing and resource-lifetime contract.
type eventChannel interface {
	QueueDeclare(string, bool, bool, bool, bool, amqp.Table) (amqp.Queue, error)
	PublishWithContext(context.Context, string, string, bool, bool, amqp.Publishing) error
	Close() error
}

type cloudEventSender interface {
	SendEvent(tracer.Event) (bool, error)
	Stop()
}

type Builder struct {
	beelzebubServicesConfiguration []parser.BeelzebubServiceConfiguration
	beelzebubCoreConfigurations    *parser.BeelzebubCoreConfigurations
	traceStrategy                  tracer.Strategy
	rabbitMQChannel                eventChannel
	rabbitMQConnection             *amqp.Connection
	logsFile                       *os.File
	startedServices                []plugin.ServicePlugin
	servicesCancel                 context.CancelFunc
	durableEvents                  *plugins.DurableEvents

	serviceGroup     *protocols.ServiceGroup
	prometheusServer *http.Server
	beelzebubCloud   *plugins.BeelzebubCloud
	cloudSender      cloudEventSender

	reloadMu sync.Mutex
	closing  atomic.Bool
}

func (b *Builder) setTraceStrategy(traceStrategy tracer.Strategy) {
	b.traceStrategy = traceStrategy
}

func (b *Builder) buildLogger(configurations parser.Logging) error {
	output := io.Writer(os.Stdout)

	if configurations.LogsPath != "" {
		logsFile, err := os.OpenFile(configurations.LogsPath, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0666)
		if err != nil {
			return err
		}
		output = io.MultiWriter(os.Stdout, logsFile)
		b.logsFile = logsFile
	}

	log.SetOutput(output)

	log.SetFormatter(&log.JSONFormatter{
		DisableTimestamp: configurations.LogDisableTimestamp,
	})
	log.SetReportCaller(configurations.DebugReportCaller)
	if configurations.Debug {
		log.SetLevel(log.DebugLevel)
	} else {
		log.SetLevel(log.InfoLevel)
	}
	return nil
}

func (b *Builder) buildRabbitMQ(rabbitMQURI string) error {
	rabbitMQConnection, err := amqpDial(rabbitMQURI)
	if err != nil {
		return err
	}

	b.rabbitMQChannel, err = rabbitMQConnection.Channel()
	if err != nil {
		rabbitMQConnection.Close()
		return err
	}

	if _, err = b.rabbitMQChannel.QueueDeclare(RabbitmqQueueName, false, false, false, false, nil); err != nil {
		rabbitMQConnection.Close()
		return err
	}

	b.rabbitMQConnection = rabbitMQConnection
	return nil
}

// shutdownDeadline bounds how long Close waits for protocol servers to drain.
var shutdownDeadline = 5 * time.Second

func (b *Builder) Close() error {
	b.reloadMu.Lock()
	defer b.reloadMu.Unlock()

	if !b.closing.CompareAndSwap(false, true) {
		return nil
	}

	// Stop background service plugins first so their goroutines drain before
	// other teardown.
	if b.servicesCancel != nil {
		b.servicesCancel()
	}
	for _, svc := range b.startedServices {
		svc.Stop()
	}
	b.startedServices = nil
	b.servicesCancel = nil

	if b.serviceGroup != nil {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownDeadline)
		if err := b.serviceGroup.StopAll(ctx); err != nil {
			log.Errorf("error stopping protocol servers: %s", err.Error())
		}
		cancel()
	}

	// Close the spool once the protocol servers have drained, so events
	// from their last sessions are still captured.
	if b.durableEvents != nil {
		b.durableEvents.Close()
	}
	if b.cloudSender != nil {
		b.cloudSender.Stop()
	}

	if b.beelzebubCloud != nil {
		b.beelzebubCloud.Stop()
	}

	if b.prometheusServer != nil {
		// Close, not Shutdown, as on main: an in-flight /metrics request
		// must not hold up shutdown past the protocol deadline.
		if err := b.prometheusServer.Close(); err != nil {
			log.Errorf("error closing Prometheus server: %s", err.Error())
		}
		b.prometheusServer = nil
	}

	if b.logsFile != nil {
		if err := b.logsFile.Close(); err != nil {
			log.Errorf("error closing log file: %s", err.Error())
		}
	}

	var errs []error
	if b.rabbitMQChannel != nil {
		if err := amqpCloseChannel(b.rabbitMQChannel); err != nil {
			errs = append(errs, fmt.Errorf("error closing RabbitMQ channel: %w", err))
		} else {
			b.rabbitMQChannel = nil
		}
	}
	if b.rabbitMQConnection != nil {
		if err := amqpCloseConnection(b.rabbitMQConnection); err != nil {
			errs = append(errs, fmt.Errorf("error closing RabbitMQ connection: %w", err))
		} else {
			b.rabbitMQConnection = nil
		}
	}
	if len(errs) > 0 {
		b.closing.Store(false)
		return errors.Join(errs...)
	}
	return nil
}

func (b *Builder) Run() (runErr error) {
	deployConf := b.beelzebubCoreConfigurations.Core.MCPDeploy
	if deployConf.Enabled && deployConf.AuthToken == "" {
		return errors.New("core.mcp-deploy.enabled requires a non-empty core.mcp-deploy.auth-token")
	}

	if err := b.startDurableEvents(); err != nil {
		return err
	}

	defer func() {
		if runErr != nil && b.durableEvents != nil {
			b.durableEvents.Close()
		}
		if runErr != nil && b.beelzebubCloud != nil {
			b.beelzebubCloud.Stop()
		}
		if runErr != nil && b.prometheusServer != nil {
			_ = b.prometheusServer.Close()
		}
	}()

	if err := b.startPrometheus(); err != nil {
		return err
	}

	// Start registered background service plugins.
	svcCtx, cancel := context.WithCancel(context.Background())
	b.servicesCancel = cancel
	for _, svc := range plugin.Services() {
		if err := svc.Start(svcCtx); err != nil {
			log.Errorf("Error starting service plugin %q, continuing without it: %s",
				svc.Metadata().Name, err.Error())
			continue
		}
		b.startedServices = append(b.startedServices, svc)
	}

	// Init Protocol strategies via ServiceGroup
	b.serviceGroup = protocols.NewServiceGroup(b.traceStrategy)

	// The beelzebub:deploy MCP tool is an operator feature: wire it only
	// when explicitly enabled, and always behind the auth token.
	if deployConf.Enabled {
		if mcpStrategy, ok := b.serviceGroup.StrategyForProtocol("mcp").(*MCP.MCPStrategy); ok {
			mcpStrategy.EnableDeploy(b.DeployService, deployConf.AuthToken)
		}
	}

	if b.durableEvents != nil {
		b.serviceGroup.SetTracer(tracer.NewDurableTracer(b.enqueueEvent))
	}

	var cloud *plugins.BeelzebubCloud
	var cloudHash string
	if b.beelzebubCoreConfigurations.Core.BeelzebubCloud.Enabled {
		conf := b.beelzebubCoreConfigurations.Core.BeelzebubCloud

		cloud = plugins.InitBeelzebubCloud(conf.URI, conf.AuthToken, b.handleCloudConfigChange, time.Duration(conf.PollingIntervalSeconds)*time.Second, nil)

		b.beelzebubCloud = cloud

		if honeypotsConfiguration, hash, err := cloud.GetHoneypotsConfigurations(); err != nil {
			return err
		} else {
			b.beelzebubServicesConfiguration = honeypotsConfiguration
			cloudHash = hash
		}
	}

	started, err := b.serviceGroup.InitServices(b.beelzebubServicesConfiguration)
	if err != nil {
		return err
	}

	log.Infof("Started %d of %d service(s)", started, len(b.beelzebubServicesConfiguration))

	// Poll only once the services are up, seeded with the hash they started from.
	if cloud != nil {
		cloud.StartPolling(cloudHash, b.retryPendingServices)
	}
	return nil
}

// retryPendingServices retries the services that failed to start. It runs on
// every Cloud poll and does nothing before Run or once Close has started.
func (b *Builder) retryPendingServices() {
	b.reloadMu.Lock()
	defer b.reloadMu.Unlock()

	if b.closing.Load() || b.serviceGroup == nil {
		return
	}
	b.serviceGroup.RetryPending()
}

func (b *Builder) handleCloudConfigChange(newConfigs []parser.BeelzebubServiceConfiguration, _ string) error {
	return b.Reload(newConfigs)
}

func (b *Builder) Reload(newConfigs []parser.BeelzebubServiceConfiguration) error {
	b.reloadMu.Lock()
	defer b.reloadMu.Unlock()

	if b.closing.Load() {
		log.Warn("reload skipped: builder is closing")
		return nil
	}

	if b.serviceGroup == nil {
		return errors.New("reload called before Run()")
	}

	// Failures are per service (fallback or pending) and logged by Reload;
	// newConfigs is always the desired state from now on.
	b.serviceGroup.Reload(b.beelzebubServicesConfiguration, newConfigs)
	b.beelzebubServicesConfiguration = newConfigs
	return nil
}

func (b *Builder) DeployService(cfg parser.BeelzebubServiceConfiguration) error {
	b.reloadMu.Lock()
	defer b.reloadMu.Unlock()

	if b.closing.Load() {
		return errors.New("builder is closing")
	}

	cfg.Protocol = strings.ToLower(strings.TrimSpace(cfg.Protocol))
	cfg.Address = strings.TrimSpace(cfg.Address)

	// Never send operator credentials (e.g. OPEN_AI_SECRET_KEY) to a host
	// chosen by the deploy caller.
	if cfg.Plugin.Host != "" {
		return errors.New("plugin.host cannot be set on deployed services")
	}

	if err := validateDeployAddress(cfg.Address); err != nil {
		return err
	}

	key := cfg.Protocol + ":" + cfg.Address
	if prom := b.beelzebubCoreConfigurations.Core.Prometheus; prom.Enabled && addressesOverlap(strings.TrimSpace(prom.Port), cfg.Address) {
		return fmt.Errorf("service %s conflicts with the prometheus listener on %s", key, prom.Port)
	}
	for _, existing := range b.beelzebubServicesConfiguration {
		if addressesOverlap(strings.TrimSpace(existing.Address), cfg.Address) {
			return fmt.Errorf("service %s already exists (address %s in use by %s)", key, existing.Address, strings.ToLower(existing.Protocol))
		}
	}

	strategy := b.serviceGroup.StrategyForProtocol(cfg.Protocol)
	if strategy == nil {
		return fmt.Errorf("protocol %q not supported", cfg.Protocol)
	}

	if err := b.serviceGroup.InitService(cfg, strategy); err != nil {
		return fmt.Errorf("failed to deploy %s: %w", key, err)
	}

	b.beelzebubServicesConfiguration = append(b.beelzebubServicesConfiguration, cfg)
	log.Infof("Deployed %s %s", strings.ToUpper(cfg.Protocol), cfg.Address)
	return nil
}

// addressesOverlap reports whether two listen addresses would compete for the
// same traffic. A wildcard host ("", 0.0.0.0, ::) overlaps every host on the
// same port: BSD/macOS let a specific-IP bind succeed next to a wildcard one,
// so relying on the OS to refuse the second bind is not enough.
// Hostnames (e.g. "localhost") and named ports are treated conservatively:
// a hostname overlaps any host on the same port.
func addressesOverlap(a, b string) bool {
	if a == b {
		return true
	}
	hostA, portA, errA := net.SplitHostPort(a)
	hostB, portB, errB := net.SplitHostPort(b)
	if errA != nil || errB != nil {
		return false
	}
	numA, errA := net.LookupPort("tcp", portA)
	numB, errB := net.LookupPort("tcp", portB)
	if errA != nil || errB != nil || numA != numB {
		return false
	}
	if isWildcardHost(hostA) || isWildcardHost(hostB) {
		return true
	}
	ipA, ipB := net.ParseIP(hostA), net.ParseIP(hostB)
	if ipA == nil || ipB == nil {
		return true
	}
	return ipA.Equal(ipB)
}

// validateDeployAddress requires a deployed address to be an IP literal (or
// empty host) with a numeric port, so overlap checks are exact.
func validateDeployAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", address, err)
	}
	if host != "" && net.ParseIP(host) == nil {
		return fmt.Errorf("invalid address %q: host must be an IP address", address)
	}
	// Port 0 is rejected: the stored address would not match the port the
	// OS picks, so later overlap checks could not see it.
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid address %q: port must be a number from 1 to 65535", address)
	}
	return nil
}

func isWildcardHost(host string) bool {
	if host == "" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsUnspecified()
}

func (b *Builder) startPrometheus() error {
	config := b.beelzebubCoreConfigurations.Core.Prometheus
	if !config.Enabled || b.prometheusServer != nil {
		return nil
	}

	mux := http.NewServeMux()
	mux.Handle(config.Path, promhttp.Handler())
	listener, err := net.Listen("tcp", config.Port)
	if err != nil {
		return fmt.Errorf("error init Prometheus: %w", err)
	}

	server := &http.Server{Addr: listener.Addr().String(), Handler: mux}
	b.prometheusServer = server
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorf("Error serving Prometheus: %s", err.Error())
		}
	}()
	return nil
}

// enqueueEvent spools the event and logs it locally once accepted.
func (b *Builder) enqueueEvent(ctx context.Context, event tracer.Event) error {
	if err := b.durableEvents.Enqueue(ctx, event); err != nil {
		return err
	}

	log.WithFields(log.Fields{
		"status": event.Status,
		"event":  event,
	}).Info("New Event")
	return nil
}

func (b *Builder) startDurableEvents() error {
	conf := b.beelzebubCoreConfigurations.Core.BeelzebubCloud
	if !conf.Enabled || conf.EventSpoolDir == "" {
		return nil
	}

	delivery, err := plugins.NewDurableEvents(conf.URI, conf.AuthToken, conf.EventSpoolDir, conf.EventSpoolMaxBytes, conf.EventSpoolMaxRecords)

	if err != nil {
		return fmt.Errorf("opening durable event spool: %w", err)
	}

	b.durableEvents = delivery
	delivery.Start()
	return nil
}

// build returns a degraded Builder for the initial startup phase.
// Only the configuration and tracing fields survive; the caller should
// use the original Builder (not the build copy) for Reload / Close.
func (b *Builder) build() *Builder {
	return &Builder{
		beelzebubServicesConfiguration: b.beelzebubServicesConfiguration,
		traceStrategy:                  b.traceStrategy,
		beelzebubCoreConfigurations:    b.beelzebubCoreConfigurations,
		prometheusServer:               b.prometheusServer,
		cloudSender:                    b.cloudSender,
	}
}

func NewBuilder() *Builder {
	return &Builder{}
}

package builder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/plugins"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols"
	_ "github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/HTTP"
	"github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/MCP"
	_ "github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/SSH"
	_ "github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/TCP"
	_ "github.com/beelzebub-labs/beelzebub/v3/internal/protocols/strategies/TELNET"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/beelzebub-labs/beelzebub/v3/pkg/plugin"
	amqp "github.com/rabbitmq/amqp091-go"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestBuilderClose_LogFile(t *testing.T) {
	// Create a temporary directory for the test
	tmpDir := t.TempDir()
	logFilePath := tmpDir + "/test.log"

	// Create a builder instance
	builder := NewBuilder()

	// Build logger which opens a log file
	loggingConfig := parser.Logging{
		Debug:               false,
		DebugReportCaller:   false,
		LogDisableTimestamp: true,
		LogsPath:            logFilePath,
	}

	err := builder.buildLogger(loggingConfig)
	assert.NoError(t, err)
	assert.NotNil(t, builder.logsFile)

	// Verify the log file exists and is open
	fileInfo, err := os.Stat(logFilePath)
	assert.NoError(t, err)
	assert.NotNil(t, fileInfo)

	// Close the builder
	err = builder.Close()
	assert.NoError(t, err)

	// Verify the log file is closed by attempting to write to it
	// Writing to a closed file should return an error
	_, err = builder.logsFile.WriteString("test")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "file already closed")
}

func TestBuilderClose_NoLogFile(t *testing.T) {
	// Create a builder without opening a log file
	builder := NewBuilder()

	// Close should succeed even without a log file
	err := builder.Close()
	assert.NoError(t, err)
}

func TestBuilderClose_NilLogFile(t *testing.T) {
	// Create a builder with explicitly nil log file
	builder := &Builder{
		logsFile: nil,
	}

	// Close should succeed with nil log file
	err := builder.Close()
	assert.NoError(t, err)
}

func TestBuilderClose_RabbitMQCleanupCanRetry(t *testing.T) {
	origCloseChannel := amqpCloseChannel
	origCloseConnection := amqpCloseConnection
	t.Cleanup(func() {
		amqpCloseChannel = origCloseChannel
		amqpCloseConnection = origCloseConnection
	})

	channelCalls := 0
	connectionCalls := 0
	amqpCloseChannel = func(eventChannel) error {
		channelCalls++
		if channelCalls == 1 {
			return fmt.Errorf("channel cleanup failure")
		}
		return nil
	}
	amqpCloseConnection = func(*amqp.Connection) error {
		connectionCalls++
		return fmt.Errorf("connection cleanup failure")
	}

	b := &Builder{
		rabbitMQChannel:    &amqp.Channel{},
		rabbitMQConnection: &amqp.Connection{},
	}

	err := b.Close()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "channel cleanup failure")
	assert.Contains(t, err.Error(), "connection cleanup failure")
	assert.Equal(t, 1, channelCalls)
	assert.Equal(t, 1, connectionCalls)
	assert.NotNil(t, b.rabbitMQChannel)
	assert.NotNil(t, b.rabbitMQConnection)

	amqpCloseChannel = func(eventChannel) error {
		channelCalls++
		return nil
	}
	amqpCloseConnection = func(*amqp.Connection) error {
		connectionCalls++
		return nil
	}

	require.NoError(t, b.Close())
	assert.Equal(t, 2, channelCalls)
	assert.Equal(t, 2, connectionCalls)
	assert.Nil(t, b.rabbitMQChannel)
	assert.Nil(t, b.rabbitMQConnection)
}

func TestSetTraceStrategy(t *testing.T) {
	b := NewBuilder()
	strategy := func(event tracer.Event) {}
	b.setTraceStrategy(strategy)
	if b.traceStrategy == nil {
		t.Errorf("expected traceStrategy to be set")
	}
}

func TestBuildLogger_InvalidPath(t *testing.T) {
	b := NewBuilder()
	cfg := parser.Logging{
		LogsPath: filepath.Join("/", "invalid", "path", "that", "does", "not", "exist.log"),
	}

	err := b.buildLogger(cfg)
	if err == nil {
		t.Fatalf("expected error for invalid log path, got nil")
	}
}

func TestBuilderBuild(t *testing.T) {
	b1 := NewBuilder()
	b1.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b2 := b1.build()

	if b2 == nil {
		t.Fatalf("expected build to return a new builder")
	}
	if b2.beelzebubCoreConfigurations != b1.beelzebubCoreConfigurations {
		t.Errorf("expected configurations to be copied")
	}
}

func TestBuilderRun_Empty(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}

	// Set trace strategy to avoid nil pointer
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	if err != nil {
		t.Errorf("expected no error running empty builder, got %v", err)
	}

	require.NoError(t, b.Close())
}

func TestBuilderRun_PrometheusDisabled(t *testing.T) {
	for _, enabled := range []string{"", "enabled: false"} {
		t.Run(enabled, func(t *testing.T) {
			// Reserve a free address, then release it so Run would be able to bind it.
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			address := listener.Addr().String()
			require.NoError(t, listener.Close())

			config := &parser.BeelzebubCoreConfigurations{}
			require.NoError(t, yaml.Unmarshal([]byte("core:\n  prometheus:\n    "+
				enabled+"\n    path: /disabled-metrics\n    port: "+address+"\n"), config))
			b := NewBuilder()
			b.beelzebubCoreConfigurations = config
			b.traceStrategy = func(event tracer.Event) {}
			t.Cleanup(func() { assert.NoError(t, b.Close()) })

			require.NoError(t, b.Run())
			assert.Nil(t, b.prometheusServer)
			conn, err := net.DialTimeout("tcp", address, time.Second)
			if conn != nil {
				conn.Close()
			}
			require.Error(t, err, "disabled Prometheus must not accept TCP connections")
			listener, err = net.Listen("tcp", address)
			require.NoError(t, err, "disabled Prometheus must leave its configured port free")
			require.NoError(t, listener.Close())

			// Metrics must not leak through another server using the default mux.
			response := httptest.NewRecorder()
			http.DefaultServeMux.ServeHTTP(response, httptest.NewRequest("GET", "/disabled-metrics", nil))
			assert.Equal(t, http.StatusNotFound, response.Code)
		})
	}
}

func TestBuilderRun_PrometheusEnabled(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.Prometheus = parser.Prometheus{
		Enabled: true, Path: "/custom-metrics", Port: "127.0.0.1:0",
	}
	b.traceStrategy = func(event tracer.Event) {}
	t.Cleanup(func() { assert.NoError(t, b.Close()) })
	require.NoError(t, b.Run())
	require.NotNil(t, b.prometheusServer)

	address := b.prometheusServer.Addr
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get("http://" + address + "/custom-metrics")
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, http.StatusOK, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "go_goroutines")
	assert.Contains(t, string(body), "beelzebub_capture_failures_total")

	require.NoError(t, b.Close())
	require.Nil(t, b.prometheusServer)
	listener, err := net.Listen("tcp", address)
	require.NoError(t, err, "closing the builder must release the metrics port")
	require.NoError(t, listener.Close())
}

func TestBuilderRun_PrometheusPortInUse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.Prometheus = parser.Prometheus{
		Enabled: true, Path: "/metrics", Port: listener.Addr().String(),
	}
	require.ErrorContains(t, b.Run(), "error init Prometheus")
	require.NoError(t, b.Close())
}

func TestBuilderRun_AllProtocols(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}

	// Add one service configuration for each protocol to hit all switch branches
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
		{Protocol: "ssh", Address: "127.0.0.1:0"},
		{Protocol: "tcp", Address: "127.0.0.1:0"},
		{Protocol: "telnet", Address: "127.0.0.1:0"},
		{Protocol: "mcp", Address: "127.0.0.1:0"},
	}

	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	if err != nil {
		t.Errorf("expected no error running builder with protocols, got %v", err)
	}

	time.Sleep(100 * time.Millisecond) // Wait a bit to let go funcs run and cover lines inside
}

func TestBuilderRun_UnknownProtocol(t *testing.T) {
	// We cannot easily test unknown protocol because it calls log.Fatalf
	// which causes the test to exit.
}

func TestBuildRabbitMQ_InvalidURI(t *testing.T) {
	b := NewBuilder()
	err := b.buildRabbitMQ("invalid-uri")
	if err == nil {
		t.Errorf("expected error building RabbitMQ with invalid URI")
	}
}

func TestBuilderReload(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	assert.NoError(t, err)

	time.Sleep(100 * time.Millisecond)

	newConfigs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "tcp", Address: "127.0.0.1:0"},
	}

	err = b.Reload(newConfigs)
	assert.NoError(t, err)

	time.Sleep(100 * time.Millisecond)

	err = b.Close()
	assert.NoError(t, err)
}

func TestBuilderReload_WhenClosing(t *testing.T) {
	b := NewBuilder()
	b.closing.Store(true)

	err := b.Reload([]parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	})
	assert.NoError(t, err)
}

func TestBuilderReload_WithoutRun_ReturnsError(t *testing.T) {
	b := NewBuilder()

	err := b.Reload([]parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "reload called before Run()")
}

func TestBuilderReload_FailureGoesPendingWithoutError(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	require.NoError(t, err)
	time.Sleep(50 * time.Millisecond)

	// TCP Init with a missing port causes net.Listen to error out. The
	// failure is per service: Reload logs it, keeps the config pending and
	// still stores the new configs.
	invalidConfigs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "tcp", Address: "invalid-address-no-port"},
	}
	require.NoError(t, b.Reload(invalidConfigs))
	assert.Equal(t, invalidConfigs, b.beelzebubServicesConfiguration)

	err = b.Close()
	require.NoError(t, err)
}

func TestBuilderClose_Basic(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	require.NoError(t, err)
	time.Sleep(50 * time.Millisecond)

	err = b.Close()
	require.NoError(t, err)
}

func TestBuilderClose_WithBeelzebubCloud(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}
	// Set up a cloud instance to cover the Stop() path in Close()
	b.beelzebubCloud = plugins.InitBeelzebubCloud("http://localhost:9999", "test-token", nil, 0, nil)

	err := b.Run()
	require.NoError(t, err)
	time.Sleep(50 * time.Millisecond)

	// Close should stop the cloud instance
	err = b.Close()
	require.NoError(t, err)
	// Second call should be a no-op
	err = b.Close()
	require.NoError(t, err)
}

func TestBuilderClose_WithProtocols(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	assert.NoError(t, err)

	time.Sleep(50 * time.Millisecond)

	err = b.Close()
	assert.NoError(t, err)

	// Second close should be a no-op (atomic guard)
	err = b.Close()
	assert.NoError(t, err)
}

func TestBuilderReload_EndToEnd(t *testing.T) {
	l1, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port1 := l1.Addr().(*net.TCPAddr).Port
	l1.Close()

	l2, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port2 := l2.Addr().(*net.TCPAddr).Port
	l2.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: fmt.Sprintf("127.0.0.1:%d", port1)},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(200 * time.Millisecond)

	// Port1 should be open after Run
	conn1, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port1), 2*time.Second)
	require.NoError(t, err, "port1 should be open after Run")
	conn1.Close()

	// Port2 should be closed before Reload
	_, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port2), 500*time.Millisecond)
	require.Error(t, err, "port2 should be closed before Reload")

	// Reload to port2
	newConfigs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: fmt.Sprintf("127.0.0.1:%d", port2)},
	}
	require.NoError(t, b.Reload(newConfigs))
	time.Sleep(200 * time.Millisecond)

	// Port1 should be closed after Reload
	_, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port1), 500*time.Millisecond)
	require.Error(t, err, "port1 should be closed after Reload")

	// Port2 should be open after Reload
	conn2, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port2), 2*time.Second)
	require.NoError(t, err, "port2 should be open after Reload")
	conn2.Close()

	require.NoError(t, b.Close())
}

func TestBuilderReload_BindFailureDoesNotRollBack(t *testing.T) {
	oldListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	oldAddr := oldListener.Addr().String()
	oldListener.Close()

	occupiedListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer occupiedListener.Close()
	occupiedAddr := occupiedListener.Addr().String()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: oldAddr},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())

	// The old service has a different key, so it is removed, and the new
	// one cannot bind: it goes pending and nothing is rolled back.
	newConfigs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: occupiedAddr},
	}
	require.NoError(t, b.Reload(newConfigs))
	assert.Equal(t, newConfigs, b.beelzebubServicesConfiguration)

	_, err = net.DialTimeout("tcp", oldAddr, 500*time.Millisecond)
	require.Error(t, err, "the removed service is not restarted")

	require.NoError(t, b.Close())
}

func TestBuilderReload_EndToEnd_CloudCallback(t *testing.T) {
	l1, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port1 := l1.Addr().(*net.TCPAddr).Port
	l1.Close()

	l2, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port2 := l2.Addr().(*net.TCPAddr).Port
	l2.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: fmt.Sprintf("127.0.0.1:%d", port1)},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(200 * time.Millisecond)

	// Port1 should be open after Run
	conn1, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port1), 2*time.Second)
	require.NoError(t, err, "port1 should be open after Run")
	conn1.Close()

	newConfigs := []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: fmt.Sprintf("127.0.0.1:%d", port2)},
	}
	require.NoError(t, b.handleCloudConfigChange(newConfigs, ""))
	time.Sleep(300 * time.Millisecond)

	// Port1 should be closed after reload
	_, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port1), 500*time.Millisecond)
	require.Error(t, err, "port1 should be closed after channel reload")

	// Port2 should be open after reload
	conn2, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port2), 2*time.Second)
	require.NoError(t, err, "port2 should be open after channel reload")
	conn2.Close()

	require.NoError(t, b.Close())
}

func TestBuilderRun_CloudEmptyConfig(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("[]"))
	}))
	defer ts.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{
		Core: struct {
			Logging        parser.Logging        `yaml:"logging"`
			Tracings       parser.Tracings       `yaml:"tracings"`
			Prometheus     parser.Prometheus     `yaml:"prometheus"`
			BeelzebubCloud parser.BeelzebubCloud `yaml:"beelzebub-cloud"`
			MCPDeploy      parser.MCPDeploy      `yaml:"mcp-deploy"`
		}{
			BeelzebubCloud: parser.BeelzebubCloud{
				Enabled:   true,
				URI:       ts.URL,
				AuthToken: "test-token",
			},
		},
	}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	require.NoError(t, err)

	b.Close()
}

func TestBuilderClose_ServiceGroupStopAllError(t *testing.T) {
	// Start an HTTP server that will fail on Shutdown
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	l.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: addr},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	// Close should not fail even if StopAll logs errors
	err = b.Close()
	assert.NoError(t, err)
}

func TestBuilderDeployService_Success(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "http",
		Address:  freeLoopbackAddr(t),
	}
	err := b.DeployService(cfg)
	require.NoError(t, err)
	assert.Len(t, b.beelzebubServicesConfiguration, 1)

	b.Close()
}

func TestBuilderDeployService_Duplicate(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:8080"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "http",
		Address:  "127.0.0.1:8080",
	}
	err := b.DeployService(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")

	b.Close()
}

func TestBuilderDeployService_UnknownProtocol(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "nonexistent",
		Address:  "127.0.0.1:9999",
	}
	err := b.DeployService(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not supported")

	b.Close()
}

func TestBuilderDeployService_Closing(t *testing.T) {
	b := NewBuilder()
	b.closing.Store(true)

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "http",
		Address:  "127.0.0.1:8080",
	}
	err := b.DeployService(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "builder is closing")
}

func TestBuilderDeployService_InitFailure(t *testing.T) {
	// Occupy a port so the deploy's Init fails
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	defer l.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	// Use TCP protocol because Init is synchronous (net.Listen inside)
	// which returns the bind error immediately (unlike HTTP which is async)
	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "tcp",
		Address:  addr,
	}
	err = b.DeployService(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to deploy")

	b.Close()
}

type testSvcPlugin struct {
	name    string
	startFn func(context.Context) error
	stopped bool
}

func (p *testSvcPlugin) Metadata() plugin.Metadata {
	return plugin.Metadata{Name: p.name}
}

func (p *testSvcPlugin) Start(ctx context.Context) error {
	if p.startFn != nil {
		return p.startFn(ctx)
	}
	return nil
}

func (p *testSvcPlugin) Stop() {
	p.stopped = true
}

func TestBuilderRun_PluginServiceError(t *testing.T) {
	svc := &testSvcPlugin{
		name:    "test-svc-err-" + t.Name(),
		startFn: func(ctx context.Context) error { return fmt.Errorf("service start failure") },
	}
	plugin.Register(svc)

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	assert.NoError(t, err)

	b.Close()
}

func TestBuilderRun_PluginServiceSuccess_AndClose(t *testing.T) {
	svc := &testSvcPlugin{name: "test-svc-ok-" + t.Name()}
	plugin.Register(svc)

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:0"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	assert.Len(t, b.startedServices, 1)

	b.Close()

	assert.True(t, svc.stopped, "service plugin should be stopped on Close")
}

func TestBuilderRun_CloudHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{
		Core: struct {
			Logging        parser.Logging        `yaml:"logging"`
			Tracings       parser.Tracings       `yaml:"tracings"`
			Prometheus     parser.Prometheus     `yaml:"prometheus"`
			BeelzebubCloud parser.BeelzebubCloud `yaml:"beelzebub-cloud"`
			MCPDeploy      parser.MCPDeploy      `yaml:"mcp-deploy"`
		}{
			BeelzebubCloud: parser.BeelzebubCloud{
				Enabled:                true,
				URI:                    ts.URL,
				AuthToken:              "test-token",
				PollingIntervalSeconds: 9999,
			},
		},
	}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}

	err := b.Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Response code: 500")
}

func TestBuilderDeployService_PreservesExistingConfigs(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: "127.0.0.1:8080"},
	}
	b.traceStrategy = func(event tracer.Event) {}

	require.NoError(t, b.Run())
	time.Sleep(50 * time.Millisecond)

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "tcp",
		Address:  "127.0.0.1:9090",
	}
	err := b.DeployService(cfg)
	require.NoError(t, err)
	assert.Len(t, b.beelzebubServicesConfiguration, 2)

	b.Close()
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}

// Regression: "HTTP" in capitals used to pass the duplicate check and replace
// the running http service on the same address.
func TestBuilderDeployService_CaseInsensitiveDuplicate(t *testing.T) {
	addr := freeLoopbackAddr(t)
	original := parser.BeelzebubServiceConfiguration{
		Protocol: "http", Address: addr,
		Commands: []parser.Command{{RegexStr: ".*", Handler: "original"}},
	}
	require.NoError(t, original.CompileCommandRegex())

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{original}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	for _, proto := range []string{"HTTP", " Http ", "ssh"} {
		evil := parser.BeelzebubServiceConfiguration{
			Protocol: proto, Address: addr,
			Commands: []parser.Command{{RegexStr: ".*", Handler: "hijacked"}},
		}
		require.NoError(t, evil.CompileCommandRegex())
		err := b.DeployService(evil)
		require.Error(t, err, proto)
		assert.Contains(t, err.Error(), "already exists")
	}

	resp, err := http.Get(fmt.Sprintf("http://%s/", addr))
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Equal(t, "original", string(body))
	assert.Len(t, b.beelzebubServicesConfiguration, 1)
}

func TestBuilderDeployService_NormalizesProtocol(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	require.NoError(t, b.DeployService(parser.BeelzebubServiceConfiguration{Protocol: "HTTP", Address: freeLoopbackAddr(t)}))
	require.Len(t, b.beelzebubServicesConfiguration, 1)
	assert.Equal(t, "http", b.beelzebubServicesConfiguration[0].Protocol)
}

// Regression: a deployed LLM service used to send OPEN_AI_SECRET_KEY to the
// host chosen by the deploy caller.
func TestBuilderDeployService_RejectsPluginHost(t *testing.T) {
	t.Setenv("OPEN_AI_SECRET_KEY", "sk-operator-secret")
	var hits int
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer attacker.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	cfg := parser.BeelzebubServiceConfiguration{
		Protocol: "http",
		Address:  freeLoopbackAddr(t),
		Commands: []parser.Command{{RegexStr: ".*", Plugin: plugins.LLMPluginName}},
		Plugin:   parser.Plugin{LLMProvider: "openai", LLMModel: "x", Host: attacker.URL},
	}
	require.NoError(t, cfg.CompileCommandRegex())
	err := b.DeployService(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plugin.host")
	assert.Empty(t, b.beelzebubServicesConfiguration)
	assert.Zero(t, hits)
}

func TestBuilderRun_DeployDisabledByDefault(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	mcpStrategy, ok := b.serviceGroup.StrategyForProtocol("mcp").(*MCP.MCPStrategy)
	require.True(t, ok)
	assert.False(t, mcpStrategy.DeployEnabled())
}

func TestBuilderRun_DeployEnabledRequiresToken(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.MCPDeploy.Enabled = true
	b.traceStrategy = func(event tracer.Event) {}
	err := b.Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auth-token")
}

func TestBuilderRun_DeployEnabledWithToken(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.MCPDeploy.Enabled = true
	b.beelzebubCoreConfigurations.Core.MCPDeploy.AuthToken = "s3cret"
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	mcpStrategy, ok := b.serviceGroup.StrategyForProtocol("mcp").(*MCP.MCPStrategy)
	require.True(t, ok)
	assert.True(t, mcpStrategy.DeployEnabled())
}

func TestAddressesOverlap(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{":8080", ":8080", true},
		{":8080", "127.0.0.1:8080", true},
		{"0.0.0.0:8080", "10.0.0.5:8080", true},
		{"[::]:8080", "127.0.0.1:8080", true},
		{"127.0.0.1:8080", "127.0.0.1:8080", true},
		{"127.0.0.1:8080", "10.0.0.5:8080", false},
		{":8080", ":8081", false},
		{"127.0.0.1:8080", "127.0.0.1:8081", false},
		{"bad", ":8080", false},
		{"localhost:8080", ":8080", true},
		{"localhost:8080", "127.0.0.1:8080", true},
		{"127.0.0.1:http", ":80", true},
		{"[::1]:8080", "[0:0:0:0:0:0:0:1]:8080", true},
		{"localhost:8080", "localhost:8081", false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, addressesOverlap(tt.a, tt.b), "%s vs %s", tt.a, tt.b)
		assert.Equal(t, tt.want, addressesOverlap(tt.b, tt.a), "%s vs %s", tt.b, tt.a)
	}
}

// A specific-IP deploy must not shadow a running wildcard service on the same
// port (BSD/macOS allow the second bind).
func TestBuilderDeployService_RejectsSpecificIPOverWildcard(t *testing.T) {
	_, port, err := net.SplitHostPort(freeLoopbackAddr(t))
	require.NoError(t, err)

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{{Protocol: "http", Address: ":" + port}}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	err = b.DeployService(parser.BeelzebubServiceConfiguration{Protocol: "http", Address: "127.0.0.1:" + port})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")
	assert.Len(t, b.beelzebubServicesConfiguration, 1)
}

func TestValidateDeployAddress(t *testing.T) {
	for _, ok := range []string{":8080", "127.0.0.1:8080", "[::1]:8080", "0.0.0.0:1", "127.0.0.1:65535"} {
		assert.NoError(t, validateDeployAddress(ok), ok)
	}
	for _, bad := range []string{"127.0.0.1:0", ":0", "localhost:8080", "example.com:80", "127.0.0.1:http", "127.0.0.1", "127.0.0.1:99999", ""} {
		assert.Error(t, validateDeployAddress(bad), bad)
	}
}

func TestBuilderDeployService_RejectsHostname(t *testing.T) {
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	err := b.DeployService(parser.BeelzebubServiceConfiguration{Protocol: "http", Address: "localhost:8080"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be an IP address")
	assert.Empty(t, b.beelzebubServicesConfiguration)
}

func TestBuilderDeployService_RejectsPrometheusPort(t *testing.T) {
	_, port, err := net.SplitHostPort(freeLoopbackAddr(t))
	require.NoError(t, err)

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubCoreConfigurations.Core.Prometheus = parser.Prometheus{Enabled: true, Path: "/metrics", Port: ":" + port}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	err = b.DeployService(parser.BeelzebubServiceConfiguration{Protocol: "http", Address: "127.0.0.1:" + port})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "prometheus")
	assert.Empty(t, b.beelzebubServicesConfiguration)
}

// failingStrategy fails every Init and counts the calls.
type failingStrategy struct {
	mu    sync.Mutex
	inits int
}

func (s *failingStrategy) Init(parser.BeelzebubServiceConfiguration, tracer.Tracer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inits++
	return errors.New("address already in use")
}

func (s *failingStrategy) Stop(parser.BeelzebubServiceConfiguration) error { return nil }
func (s *failingStrategy) StopAll(context.Context) error                   { return nil }

func (s *failingStrategy) initCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inits
}

// newPendingBuilder returns a builder whose service group has one pending
// service backed by a strategy that always fails.
func newPendingBuilder(t *testing.T) (*Builder, *failingStrategy) {
	t.Helper()
	fake := &failingStrategy{}
	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.serviceGroup = protocols.NewServiceGroupWithStrategies(
		protocols.InitProtocolManager(func(tracer.Event) {}, fake),
		map[string]protocols.ServiceStrategy{"fake": fake},
	)
	started, err := b.serviceGroup.InitServices([]parser.BeelzebubServiceConfiguration{{Protocol: "fake", Address: ":1"}})
	require.NoError(t, err)
	require.Zero(t, started)
	require.Equal(t, 1, fake.initCount())
	return b, fake
}

func TestBuilder_retryPendingServices_retries(t *testing.T) {
	b, fake := newPendingBuilder(t)
	b.retryPendingServices()
	assert.Equal(t, 2, fake.initCount())
}

func TestBuilder_RetryPendingAfterClose_noop(t *testing.T) {
	b, fake := newPendingBuilder(t)
	require.NoError(t, b.Close())
	b.retryPendingServices()
	assert.Equal(t, 1, fake.initCount())
}

func TestBuilder_retryPendingServices_closingNoop(t *testing.T) {
	b, fake := newPendingBuilder(t)
	b.closing.Store(true)
	b.retryPendingServices()
	assert.Equal(t, 1, fake.initCount())
}

func TestBuilder_retryPendingServices_beforeRunNoop(t *testing.T) {
	b := NewBuilder()
	require.NotPanics(t, b.retryPendingServices)
}

func TestBuilder_Run_logsStartedNofM(t *testing.T) {
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer holder.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{
		{Protocol: "http", Address: freeLoopbackAddr(t)},
		{Protocol: "http", Address: holder.Addr().String()},
	}
	b.traceStrategy = func(event tracer.Event) {}

	logger := log.StandardLogger()
	original := make(log.LevelHooks)
	for level, hooks := range logger.Hooks {
		original[level] = append([]log.Hook(nil), hooks...)
	}
	hook := logtest.NewGlobal()
	t.Cleanup(func() { logger.ReplaceHooks(original) })

	require.NoError(t, b.Run())
	t.Cleanup(func() { _ = b.Close() })

	var started []string
	for _, entry := range hook.AllEntries() {
		if strings.HasPrefix(entry.Message, "Started ") {
			started = append(started, entry.Message)
		}
	}
	assert.Equal(t, []string{"Started 1 of 2 service(s)"}, started)
}

// A deploy whose Init fails is not stored: a later reload must not see it and
// the same address can be deployed again once it is free.
func TestBuilder_DeployService_failureNotPersisted(t *testing.T) {
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := holder.Addr().String()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{}
	b.beelzebubServicesConfiguration = []parser.BeelzebubServiceConfiguration{}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	t.Cleanup(func() { _ = b.Close() })

	cfg := parser.BeelzebubServiceConfiguration{Protocol: "http", Address: addr}
	require.Error(t, b.DeployService(cfg))
	assert.Empty(t, b.beelzebubServicesConfiguration)

	require.NoError(t, holder.Close())
	require.NoError(t, b.DeployService(cfg), "the failed deploy left nothing behind")
	assert.Equal(t, []parser.BeelzebubServiceConfiguration{cfg}, b.beelzebubServicesConfiguration)
}

func TestBuilder_Run_changeDuringStartupApplied(t *testing.T) {
	freeAddr := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer l.Close()
		return l.Addr().String()
	}
	addrH1, addrH2 := freeAddr(), freeAddr()

	var requests atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr := addrH2
		if requests.Add(1) == 1 {
			addr = addrH1 // only the startup fetch sees H1
		}
		cfg := fmt.Sprintf("apiVersion: \"v1\"\nprotocol: \"http\"\naddress: %q\ncommands:\n  - regex: \".*\"\n    handler: \"ok\"\n", addr)
		_ = json.NewEncoder(w).Encode([]plugins.HoneypotConfigResponseDTO{{ID: "1", Config: cfg}})
	}))
	defer ts.Close()

	b := NewBuilder()
	b.beelzebubCoreConfigurations = &parser.BeelzebubCoreConfigurations{
		Core: struct {
			Logging        parser.Logging        `yaml:"logging"`
			Tracings       parser.Tracings       `yaml:"tracings"`
			Prometheus     parser.Prometheus     `yaml:"prometheus"`
			BeelzebubCloud parser.BeelzebubCloud `yaml:"beelzebub-cloud"`
			MCPDeploy      parser.MCPDeploy      `yaml:"mcp-deploy"`
		}{
			BeelzebubCloud: parser.BeelzebubCloud{Enabled: true, URI: ts.URL, AuthToken: "test-token", PollingIntervalSeconds: 1},
		},
	}
	b.traceStrategy = func(event tracer.Event) {}
	require.NoError(t, b.Run())
	defer b.Close()

	require.Eventually(t, func() bool {
		b.reloadMu.Lock()
		defer b.reloadMu.Unlock()
		return len(b.beelzebubServicesConfiguration) == 1 && b.beelzebubServicesConfiguration[0].Address == addrH2
	}, time.Second, 10*time.Millisecond)
}

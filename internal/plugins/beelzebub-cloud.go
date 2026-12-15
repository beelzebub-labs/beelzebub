package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/beelzebub-labs/beelzebub/v3/internal/parser"
	"github.com/beelzebub-labs/beelzebub/v3/internal/tracer"
	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
)

type OnConfigChanged func(newConfigs []parser.BeelzebubServiceConfiguration, hash string) error

type EventDTO struct {
	EventKey        string `json:",omitempty"`
	DateTime        string
	RemoteAddr      string
	Protocol        string
	Command         string
	CommandRaw      string `json:",omitempty"`
	CommandOutput   string
	Status          string
	Msg             string
	ID              string
	Environ         string
	User            string
	Password        string
	Client          string
	Headers         string
	HeadersMap      map[string][]string
	Cookies         string
	UserAgent       string
	HostHTTPRequest string
	Body            string
	HTTPMethod      string
	RequestURI      string
	Description     string
	SourceIp        string
	SourcePort      string
	TLSServerName   string
	Metadata        map[string]string `json:",omitempty"`
}

type BeelzebubCloud struct {
	URI             string
	AuthToken       string
	client          *resty.Client
	PollingInterval time.Duration
	eventTimeout    time.Duration
	configTimeout   time.Duration
	ctx             context.Context
	cancel          context.CancelFunc
	onChange        OnConfigChanged

	// warnedMu guards warned, the configs whose validation issues were
	// already logged, so each poll does not repeat the same warning.
	warnedMu sync.Mutex
	warned   map[string]struct{}
}

type HoneypotConfigResponseDTO struct {
	ID            string `json:"id"`
	Config        string `json:"config"`
	TokenID       string `json:"tokenId"`
	LastUpdatedOn string `json:"lastUpdatedOn"`
}

const (
	eventRequestTimeout  = 10 * time.Second
	configRequestTimeout = 30 * time.Second
)

func InitBeelzebubCloud(uri, authToken string, onChange OnConfigChanged, pollingInterval time.Duration, client *resty.Client) *BeelzebubCloud {
	ctx, cancel := context.WithCancel(context.Background())
	if pollingInterval <= 0 {
		pollingInterval = 15 * time.Second
	}
	if client == nil {
		client = resty.New()
	}
	beelzebubCloud := &BeelzebubCloud{
		URI:             uri,
		AuthToken:       authToken,
		client:          client,
		PollingInterval: pollingInterval,
		eventTimeout:    eventRequestTimeout,
		configTimeout:   configRequestTimeout,
		ctx:             ctx,
		cancel:          cancel,
		onChange:        onChange,
	}
	return beelzebubCloud
}

// StartPolling starts the change-detection loop seeded with baselineHash, the
// hash of the configuration the services were started with, so a change made
// while they were starting is detected on the first poll. onPoll (optional)
// runs after every successful fetch, after onChange when there was a change.
// It does nothing when there is no onChange callback.
func (beelzebubCloud *BeelzebubCloud) StartPolling(baselineHash string, onPoll func()) {
	if beelzebubCloud.onChange == nil {
		return
	}
	go func() {
		if err := beelzebubCloud.verifyConfigurationsChanged(baselineHash, onPoll); err != nil {
			log.Errorf("Error verify configurations changed: %s", err.Error())
		}
	}()
}

func (beelzebubCloud *BeelzebubCloud) SendEvent(event tracer.Event) (bool, error) {
	eventDTO, err := beelzebubCloud.mapToEventDTO(event)
	if err != nil {
		return false, err
	}

	requestJson, err := json.Marshal(eventDTO)
	if err != nil {
		return false, err
	}

	if beelzebubCloud.AuthToken == "" {
		return false, errors.New("authToken is empty")
	}

	ctx, cancel := context.WithTimeout(beelzebubCloud.ctx, beelzebubCloud.eventTimeout)
	defer cancel()

	response, err := beelzebubCloud.client.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetBody(requestJson).
		SetHeader("Authorization", beelzebubCloud.AuthToken).
		SetResult(&tracer.Event{}).
		Post(fmt.Sprintf("%s/events", beelzebubCloud.URI))

	if err != nil {
		return false, err
	}

	return response.StatusCode() == 200, nil
}

func (beelzebubCloud *BeelzebubCloud) GetHoneypotsConfigurations() ([]parser.BeelzebubServiceConfiguration, string, error) {
	if beelzebubCloud.AuthToken == "" {
		return nil, "", errors.New("authToken is empty")
	}

	ctx, cancel := context.WithTimeout(beelzebubCloud.ctx, beelzebubCloud.configTimeout)
	defer cancel()

	response, err := beelzebubCloud.client.R().
		SetContext(ctx).
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", beelzebubCloud.AuthToken).
		SetResult([]HoneypotConfigResponseDTO{}).
		Get(fmt.Sprintf("%s/honeypots", beelzebubCloud.URI))

	if err != nil {
		return nil, "", err
	}

	if response.StatusCode() != 200 {
		return nil, "", errors.New(fmt.Sprintf("Response code: %v, error: %s", response.StatusCode(), string(response.Body())))
	}

	var honeypotsConfig []HoneypotConfigResponseDTO

	if err = json.Unmarshal(response.Body(), &honeypotsConfig); err != nil {
		return nil, "", fmt.Errorf("failed to parse honeypots response: %w, body: %s", err, string(response.Body()))
	}

	var servicesConfiguration = make([]parser.BeelzebubServiceConfiguration, 0)
	var localHashBuilder strings.Builder
	warnedNow := make(map[string]struct{})

	for _, honeypotConfig := range honeypotsConfig {
		var honeypotsConfig parser.BeelzebubServiceConfiguration

		if err = yaml.Unmarshal([]byte(honeypotConfig.Config), &honeypotsConfig); err != nil {
			return nil, "", err
		}
		if err := honeypotsConfig.CompileCommandRegex(); err != nil {
			return nil, "", fmt.Errorf("unable to load service config from cloud: invalid regex: %v", err)
		}
		if err := honeypotsConfig.CompileTrustedProxies(); err != nil {
			return nil, "", fmt.Errorf("unable to load service config from cloud: TrustedProxies %v", err)
		}
		// Validation findings are reported but do not block loading: Cloud
		// configs were never validated before, and rejecting one would drop
		// the whole set (startup failure or no further reloads).
		if validation := parser.Validate([]parser.BeelzebubServiceConfiguration{honeypotsConfig}, nil); validation.TotalErrors > 0 {
			var messages []string
			for _, result := range validation.Results {
				for _, issue := range result.Issues {
					if issue.Level == parser.LevelError {
						messages = append(messages, issue.Message)
					}
				}
			}
			key := honeypotConfig.ID + "\x00" + honeypotConfig.Config
			warnedNow[key] = struct{}{}
			if !beelzebubCloud.alreadyWarned(key) {
				log.Warnf("cloud service config %s %s (id %s) has validation issues, loading it anyway: %s",
					honeypotsConfig.Protocol, honeypotsConfig.Address, honeypotConfig.ID, strings.Join(messages, "; "))
			}
		}
		servicesConfiguration = append(servicesConfiguration, honeypotsConfig)

		if hashCode, err := honeypotsConfig.HashCode(); err != nil {
			return nil, "", err
		} else {
			localHashBuilder.WriteString(hashCode)
		}

	}

	beelzebubCloud.warnedMu.Lock()
	beelzebubCloud.warned = warnedNow
	beelzebubCloud.warnedMu.Unlock()

	return servicesConfiguration, localHashBuilder.String(), nil
}

// alreadyWarned reports whether the last successful fetch already logged the
// validation issues of the config identified by key.
func (beelzebubCloud *BeelzebubCloud) alreadyWarned(key string) bool {
	beelzebubCloud.warnedMu.Lock()
	defer beelzebubCloud.warnedMu.Unlock()
	_, ok := beelzebubCloud.warned[key]
	return ok
}

func (beelzebubCloud *BeelzebubCloud) Stop() {
	beelzebubCloud.cancel()
	beelzebubCloud.client.GetClient().CloseIdleConnections()
}

// checkConfigurationsChanged fetches the configurations and reports whether
// their hash differs from lastHash. An empty lastHash never counts as a change.
func (beelzebubCloud *BeelzebubCloud) checkConfigurationsChanged(lastHash string) (configs []parser.BeelzebubServiceConfiguration, newHash string, changed bool, err error) {
	configs, configurationsHash, err := beelzebubCloud.GetHoneypotsConfigurations()
	if err != nil {
		return nil, "", false, err
	}
	return configs, configurationsHash, lastHash != "" && lastHash != configurationsHash, nil
}

func (beelzebubCloud *BeelzebubCloud) verifyConfigurationsChanged(baselineHash string, onPoll func()) error {
	lastHash := baselineHash
	for {
		select {
		case <-beelzebubCloud.ctx.Done():
			return nil
		default:
		}

		// The poller is seeded with the startup hash, so any difference,
		// even from an empty baseline, is a change.
		configs, newHash, err := beelzebubCloud.GetHoneypotsConfigurations()
		changed := err == nil && lastHash != newHash
		if err != nil {
			log.Errorf("Error verifying configurations changed: %s", err.Error())
			if !beelzebubCloud.waitForPollingInterval() {
				return nil
			}
			continue
		}
		if changed {
			log.Debug("Configurations changed.")
			if beelzebubCloud.onChange != nil {
				if err := beelzebubCloud.onChange(configs, newHash); err != nil {
					log.Errorf("Error applying cloud configuration: %s", err.Error())
					if !beelzebubCloud.waitForPollingInterval() {
						return nil
					}
					continue
				}
			}
		}
		lastHash = newHash
		if onPoll != nil {
			onPoll()
		}
		if !beelzebubCloud.waitForPollingInterval() {
			return nil
		}
	}
}

func (beelzebubCloud *BeelzebubCloud) waitForPollingInterval() bool {
	timer := time.NewTimer(beelzebubCloud.PollingInterval)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-beelzebubCloud.ctx.Done():
		return false
	}
}

func (beelzebubCloud *BeelzebubCloud) mapToEventDTO(event tracer.Event) (EventDTO, error) {
	eventDTO := EventDTO{
		EventKey:        event.EventKey,
		DateTime:        event.DateTime,
		RemoteAddr:      event.RemoteAddr,
		Protocol:        event.Protocol,
		Command:         event.Command,
		CommandRaw:      event.CommandRaw,
		CommandOutput:   event.CommandOutput,
		Status:          event.Status,
		Msg:             event.Msg,
		ID:              event.ID,
		Environ:         event.Environ,
		User:            event.User,
		Password:        event.Password,
		Client:          event.Client,
		Cookies:         event.Cookies,
		UserAgent:       event.UserAgent,
		HostHTTPRequest: event.HostHTTPRequest,
		Body:            event.Body,
		HTTPMethod:      event.HTTPMethod,
		RequestURI:      event.RequestURI,
		Description:     event.Description,
		SourceIp:        event.SourceIp,
		SourcePort:      event.SourcePort,
		TLSServerName:   event.TLSServerName,
		Metadata:        event.Metadata,
	}

	if len(event.Headers) > 0 {
		headersJSON, err := json.Marshal(event.Headers)
		if err != nil {
			return EventDTO{}, fmt.Errorf("failed to marshal headers: %w", err)
		}
		eventDTO.Headers = string(headersJSON)
	}

	return eventDTO, nil
}
